// Validates the ASG that galley writes for AsciiDoc files against the schema
// of the AsciiDoc Language (asciidoc-lang/asg/schema.json).
//
//   node validate.mjs --galley ../../bin/galley --schema PATH/schema.json DIR...
//
// It prints how many files give a valid ASG and the first error of each file
// that does not. Exit status 1 when a file is invalid.
import Ajv from 'ajv/dist/2020.js'
import { execFileSync } from 'node:child_process'
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join } from 'node:path'

const args = process.argv.slice(2)
let galley = 'galley', schemaFile = 'schema.json'
const dirs = []
for (let i = 0; i < args.length; i++) {
  if (args[i] === '--galley') galley = args[++i]
  else if (args[i] === '--schema') schemaFile = args[++i]
  else dirs.push(args[i])
}

// The schema has the non-standard keyword "defaults": it only fills in values.
const ajv = new Ajv({ allErrors: false, discriminator: true, strict: false })
const validate = ajv.compile(JSON.parse(readFileSync(schemaFile, 'utf8')))

function* walk(dir) {
  for (const name of readdirSync(dir)) {
    if (name === 'node_modules' || name.startsWith('.')) continue
    const p = join(dir, name)
    if (statSync(p).isDirectory()) yield* walk(p)
    else if (/\.(adoc|asciidoc|asc|ad)$/.test(name)) yield p
  }
}

let ok = 0, bad = 0, failed = 0
const kinds = new Map()
for (const dir of dirs) {
  for (const file of walk(dir)) {
    let out
    try {
      out = execFileSync(galley, ['document', 'parse', '--format', 'asg', file], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'], maxBuffer: 1 << 28 })
    } catch {
      failed++
      continue
    }
    if (validate(JSON.parse(out))) ok++
    else {
      bad++
      const e = validate.errors[0]
      const key = `${e.keyword} at ${e.schemaPath.replace(/\/\d+\//g, '/N/')}`
      kinds.set(key, (kinds.get(key) ?? []).concat(`${file}: ${e.instancePath} ${e.message}`))
    }
  }
}
console.log(`valid ${ok}, invalid ${bad}, galley failed ${failed}`)
for (const [k, files] of [...kinds].sort((a, b) => b[1].length - a[1].length)) {
  console.log(`\n${files.length} x ${k}\n  e.g. ${files[0]}`)
}
process.exit(bad > 0 ? 1 : 0)
