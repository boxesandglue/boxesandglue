import * as A from '@asciidoctor/core'
import { readFileSync } from 'node:fs'
const f = process.argv[2]
const doc = await A.load(readFileSync(f,'utf8'),{safe:'safe',base_dir:f.replace(/\/[^/]*$/,'')})
const w=(bs,d=0)=>{for(const b of bs){console.log(' '.repeat(d)+b.getContext()+(b.getContext()==='paragraph'?' '+JSON.stringify(b.getSource().slice(0,50)):'')); if(b.getContext()==='ulist'||b.getContext()==='olist') b.getItems().forEach(i=>{console.log(' '.repeat(d+1)+'item');w(i.getBlocks(),d+2)}); else if (b.getBlocks && b.getContext()!=='dlist') w(b.getBlocks(),d+1)}}
w(doc.getBlocks())
