// Compares the block structure that galley reads with the one Asciidoctor.js
// reads, for every .adoc file under the given directories.
//
//   cd tools/compare && npm install
//   node compare.mjs --galley ../../bin/galley --out report.md DIR...
//
// A document "matches" when both give the same tree of block kinds (a shape);
// its titles and paragraph texts are compared apart.
import * as Asciidoctor from '@asciidoctor/core'
import { execFileSync } from 'node:child_process'
import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { basename, dirname, join, relative } from 'node:path'

const args = process.argv.slice(2)
let galley = 'galley'
let out = 'report.md'
const roots = []
for (let i = 0; i < args.length; i++) {
  if (args[i] === '--galley') galley = args[++i]
  else if (args[i] === '--out') out = args[++i]
  else roots.push(args[i])
}

function files(dir) {
  const found = []
  for (const name of readdirSync(dir)) {
    if (name === 'node_modules' || name === '.git') continue
    const p = join(dir, name)
    const s = statSync(p)
    if (s.isDirectory()) found.push(...files(p))
    else if (/\.(adoc|asciidoc|asc)$/.test(name)) found.push(p)
  }
  return found
}

const entities = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'", nbsp: ' ' }
function plain(html) {
  return String(html ?? '')
    .replace(/<[^>]*>/g, '')
    .replace(/&(?:#(\d+)|#x([0-9a-f]+)|(\w+));/gi, (m, d, h, n) =>
      d ? String.fromCodePoint(+d) : h ? String.fromCodePoint(parseInt(h, 16)) : entities[n] ?? m)
    .replace(/\s+/g, ' ')
    .trim()
}

// --- the Asciidoctor side ---------------------------------------------------

const contexts = {
  thematic_break: 'break', page_break: 'break', floating_title: 'discrete',
}

async function refBlocks(blocks) {
  const out = []
  for (const b of blocks) {
    const ctx = b.getContext()
    if (ctx === 'preamble') { out.push(...await refBlocks(b.getBlocks())); continue }
    out.push(await refBlock(b, ctx))
  }
  return out
}

async function refItem(item) {
  if (!item) return { text: false, c: [] }
  return { text: item.hasText(), c: await refBlocks(item.getBlocks()) }
}

async function refBlock(b, ctx) {
  const n = { t: contexts[ctx] ?? ctx }
  switch (ctx) {
    case 'section':
      n.level = b.getLevel(); n.title = plain(await b.getTitle()); n.c = await refBlocks(b.getBlocks())
      break
    case 'paragraph':
      n.text = plain(await b.getContent())
      break
    case 'ulist': case 'olist':
      n.items = await Promise.all(b.getItems().map(refItem))
      break
    case 'dlist':
      n.items = await Promise.all(b.getItems().map(async ([terms, dd]) => ({ terms: terms.length, ...await refItem(dd) })))
      break
    case 'table':
      n.cols = b.columns.length
      n.rows = b.rows.head.length + b.rows.body.length + b.rows.foot.length
      break
    case 'listing': case 'literal': case 'pass': case 'stem': case 'image':
    case 'video': case 'audio': case 'toc': case 'colist': case 'discrete':
      break
    default:
      n.c = await refBlocks(b.getBlocks?.() ?? [])
  }
  return n
}

async function reference(file) {
  const doc = await Asciidoctor.load(readFileSync(file, 'utf8'), {
    safe: 'safe', base_dir: dirname(file), attributes: { 'allow-uri-read': false },
  })
  return await refBlocks(doc.getBlocks())
}

// --- the galley side --------------------------------------------------------

const inlineText = (ins = []) => ins.map(n => {
  switch (n.type) {
    case 'text': case 'passthrough': case 'stem': return n.value
    case 'line-break': return '\n'
    case 'link': return n.content?.length ? inlineText(n.content) : n.target
    case 'image': return n.alt ?? ''
    case 'index-term': return n.visible ? n.terms.at(-1) : ''
    case 'anchor': return ''
    case 'footnote': return ''
    default: return inlineText(n.content)
  }
}).join('')

const galleyKinds = { thematic: 'break', page: 'break' }

function galBlocks(blocks = []) { return blocks.map(galBlock) }

function galItem(it, dl) {
  const bs = it.blocks ?? []
  const text = bs.length > 0 && bs[0].type === 'paragraph'
  const n = { text, c: galBlocks(text ? bs.slice(1) : bs) }
  if (dl) n.terms = (it.terms ?? []).length
  return n
}

function galBlock(b) {
  switch (b.type) {
    case 'section':
      if (b.style === 'discrete' || b.style === 'float') return { t: 'discrete' }
      return { t: 'section', level: b.level, title: plain(inlineText(b.title)), c: galBlocks(b.blocks) }
    case 'paragraph':
      return { t: 'paragraph', text: plain(inlineText(b.content)) }
    case 'list': {
      const t = { unordered: 'ulist', ordered: 'olist', description: 'dlist', callout: 'colist' }[b.variant]
      if (t === 'colist') return { t }
      return { t, items: (b.items ?? []).map(i => galItem(i, b.variant === 'description')) }
    }
    case 'break': return { t: 'break' }
    case 'table': return { t: 'table', cols: (b.columns ?? []).length, rows: (b.header ?? []).length + (b.body ?? []).length + (b.footer ?? []).length }
    case 'macro': return { t: b.name }
    case 'block': {
      const name = b.name
      if (['listing', 'literal', 'pass'].includes(name)) return { t: name }
      return { t: name, c: b.simple ? [] : galBlocks(b.blocks) }
    }
  }
  return { t: b.type }
}

function galleyShape(file) {
  const raw = execFileSync(galley, ['document', 'parse', '-S', 'safe', file], { maxBuffer: 1 << 30, stdio: ['ignore', 'pipe', 'ignore'] })
  return galBlocks(JSON.parse(raw).blocks)
}

// --- comparison -------------------------------------------------------------

const rel = r => `${basename(r.root)}/${relative(r.root, r.file)}`
const label = n => (n.t === 'section' ? `section${n.level}` : n.t)

// diff returns the first difference in shape, as "path: galley vs asciidoctor".
function diff(g, r, path = '') {
  const kids = n => n.c ?? []
  for (let i = 0; i < Math.max(g.length, r.length); i++) {
    const here = `${path}/${i}`
    if (!g[i]) return `${here}: galley has nothing, asciidoctor has ${label(r[i])}`
    if (!r[i]) return `${here}: galley has ${label(g[i])}, asciidoctor has nothing`
    if (label(g[i]) !== label(r[i])) return `${here}: galley ${label(g[i])}, asciidoctor ${label(r[i])}`
    if (g[i].t === 'table' && (g[i].cols !== r[i].cols || g[i].rows !== r[i].rows)) {
      return `${here}: table galley ${g[i].cols}x${g[i].rows}, asciidoctor ${r[i].cols}x${r[i].rows}`
    }
    if (g[i].items || r[i].items) {
      const gi = g[i].items ?? [], ri = r[i].items ?? []
      if (gi.length !== ri.length) return `${here}: ${label(g[i])} has ${gi.length} items, asciidoctor ${ri.length}`
      for (let j = 0; j < gi.length; j++) {
        if (gi[j].text !== ri[j].text) return `${here}/item${j}: text ${gi[j].text} vs ${ri[j].text}`
        const d = diff(gi[j].c, ri[j].c, `${here}/item${j}`)
        if (d) return d
      }
    }
    const d = diff(kids(g[i]), kids(r[i]), here)
    if (d) return d
  }
  return null
}

// texts lists the titles and paragraph texts of a tree, in order.
function texts(blocks, acc = []) {
  for (const b of blocks) {
    if (b.t === 'section') acc.push(['title', b.title])
    if (b.t === 'paragraph') acc.push(['paragraph', b.text])
    if (b.items) for (const i of b.items) texts(i.c, acc)
    if (b.c) texts(b.c, acc)
  }
  return acc
}

function textDiffs(g, r) {
  const a = texts(g), b = texts(r)
  const bad = []
  for (let i = 0; i < Math.min(a.length, b.length); i++) {
    if (a[i][1] !== b[i][1]) bad.push({ kind: a[i][0], galley: a[i][1], ref: b[i][1] })
  }
  return bad
}

// --- run --------------------------------------------------------------------

const all = roots.flatMap(files)
const rows = []
for (const file of all) {
  const row = { file, root: roots.find(r => file.startsWith(r)) }
  try { row.ref = await reference(file) } catch (e) { row.refErr = String(e).slice(0, 100) }
  try { row.gal = galleyShape(file) } catch (e) { row.galErr = String(e).slice(0, 100) }
  if (row.ref && row.gal) {
    row.shape = diff(row.gal, row.ref)
    row.texts = textDiffs(row.gal, row.ref)
  }
  rows.push(row)
}

const ok = rows.filter(r => r.ref && r.gal)
const same = ok.filter(r => !r.shape)
const sameText = same.filter(r => r.texts.length === 0)
const pct = (n, d) => (d ? ((100 * n) / d).toFixed(1) : '0') + '%'

// what differs first, by kind of difference
const kinds = new Map()
for (const r of ok.filter(r => r.shape)) {
  const m = r.shape.match(/galley (\w+), asciidoctor (\w+)/) ?? r.shape.match(/: (galley has \w+|galley has nothing|asciidoctor has nothing|\w+ has \d+ items|text)/)
  const k = m ? (m[2] ? `${m[1]} vs ${m[2]}` : m[1]) : 'other'
  kinds.set(k, (kinds.get(k) ?? 0) + 1)
}

const lines = []
lines.push('# galley and Asciidoctor.js: block structure', '')
lines.push(`Asciidoctor.js ${Asciidoctor.getVersion()}; ${all.length} files.`, '')
lines.push('| Root | Files | Both read | Same structure | Same structure and text |', '| --- | ---: | ---: | ---: | ---: |')
for (const root of roots) {
  const rs = rows.filter(r => r.root === root), o = rs.filter(r => r.ref && r.gal), s = o.filter(r => !r.shape)
  lines.push(`| ${basename(root)} | ${rs.length} | ${o.length} | ${s.length} (${pct(s.length, o.length)}) | ${s.filter(r => r.texts.length === 0).length} |`)
}
lines.push(`| **all** | ${all.length} | ${ok.length} | ${same.length} (${pct(same.length, ok.length)}) | ${sameText.length} (${pct(sameText.length, ok.length)}) |`, '')
lines.push(`galley failed on ${rows.filter(r => r.galErr).length} files; Asciidoctor.js failed on ${rows.filter(r => r.refErr).length}.`, '')
lines.push('## First difference, by kind', '', '| Kind | Files |', '| --- | ---: |')
for (const [k, n] of [...kinds].sort((a, b) => b[1] - a[1])) lines.push(`| ${k} | ${n} |`)
const tk = new Map()
for (const r of same) for (const t of r.texts) tk.set(t.kind, (tk.get(t.kind) ?? 0) + 1)
lines.push('', `## Text differences in files with the same structure: ${[...tk].map(([k, n]) => `${k} ${n}`).join(', ') || 'none'}`, '')
lines.push('## Files with a different structure', '')
for (const r of ok.filter(r => r.shape).slice(0, 400)) lines.push(`- \`${rel(r)}\` ${r.shape}`)
lines.push('', '## Text differences (first three per file)', '')
for (const r of same.filter(r => r.texts.length).slice(0, 150)) {
  lines.push(`- \`${rel(r)}\` (${r.texts.length})`)
  for (const t of r.texts.slice(0, 3)) lines.push(`  - ${t.kind}: galley \`${t.galley.slice(0, 90)}\` / asciidoctor \`${t.ref.slice(0, 90)}\``)
}
lines.push('', '## Files one side could not read', '')
for (const r of rows.filter(r => r.galErr || r.refErr)) lines.push(`- \`${rel(r)}\` ${r.galErr ? 'galley: ' + r.galErr : ''} ${r.refErr ? 'asciidoctor: ' + r.refErr : ''}`)
writeFileSync(out, lines.join('\n') + '\n')
console.log(lines.slice(0, 14).join('\n'))
