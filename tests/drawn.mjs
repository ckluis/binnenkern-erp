// The pages that the framework draws, in a real browser: a list, a new record
// with lines, a record with its buttons, a change, and several records at once.
// The app is the ERP without its own pages for quotations and projects.
//
//   node tests/drawn.mjs /tmp/binnenkern
//
// The names of the variables are those of forms.mjs. SITE uses an app that
// runs already.
import {spawn} from 'node:child_process'
import {once} from 'node:events'
import {cp,mkdtemp,readFile,rm,writeFile} from 'node:fs/promises'
import {createRequire} from 'node:module'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {fill,open,send} from './filling.mjs'

const {chromium,webkit}=createRequire(process.env.PLAYWRIGHT||import.meta.url)('playwright-core')
const port=Number(process.env.PORT)||8396,site=process.env.SITE||`http://localhost:${port}`,work=await mkdtemp(join(tmpdir(),'drawn-'))
let server
if(!process.env.SITE){
 const own=['quotes','projects']
 await cp('app',join(work,'app'),{recursive:true,filter:x=>!x.endsWith('.data')&&!x.endsWith('/_drawn')&&!own.some(r=>x.endsWith('/pages/'+r)||x.endsWith(`/pages/${r}.html`))})
 const file=join(work,'app','app.json'),app=JSON.parse(await readFile(file,'utf8'))
 app.Drawn.push(...own);await writeFile(file,JSON.stringify(app))
 server=spawn(process.argv[2],['-app',join(work,'app'),'-port',String(port)],{stdio:['ignore','ignore','inherit']})
 for(let i=0;;i++){
  try{await fetch(site+'/app/quotes');break}catch{if(i>150)throw new Error('the server does not start');await new Promise(r=>setTimeout(r,200))}
 }
}
const browser=process.env.WEBKIT?await webkit.launch({executablePath:process.env.WEBKIT}):await chromium.launch({...process.env.CHROME?{executablePath:process.env.CHROME}:{channel:'chrome'},args:['--no-sandbox']})
const problems=[]
const start=async(options={})=>{
 const page=await(await browser.newContext({viewport:{width:1280,height:900},locale:'en-US',...options})).newPage()
 page.on('pageerror',e=>problems.push('a script fails: '+e.message))
 return page
}
const want=(yes,text)=>{if(!yes)throw new Error(text)}
const step=async(name,run,options)=>{
 const page=await start(options)
 try{await run(page);console.log('ok   '+name)}catch(e){
  problems.push(`${name}: ${e.message}`);console.log(`FAIL ${name}: ${e.message}`)
  if(process.env.SHOTS)await page.screenshot({path:join(process.env.SHOTS,name.replace(/\W+/g,'-')+'.png')}).catch(()=>{})
 }
 await page.context().close()
}
const fits=async page=>{const n=await page.evaluate(()=>document.documentElement.scrollWidth-innerWidth);want(n<=0,`${page.url()} is ${n} too wide`)}
const done=x=>want(x.status<300,`refused with ${x.status}: ${x.said}`)
let quote=''

await step('a new quotation with a line that adds up',async page=>{
 await page.goto(site+'/app/quotes')
 await page.getByRole('link',{name:'New quotation'}).click()
 const form=page.locator('form.drawn-form')
 await fill(page,form,{'quote_lines[0][qul_quantity]':'3','quote_lines[0][qul_price]':'20'})
 await page.waitForFunction(()=>[...document.querySelectorAll('[data-line] output')].some(x=>/60/.test(x.textContent)))
 done(await send(page,form))
 await page.waitForURL(/\/quotes\/\d+$/)
 quote=page.url()
 want(/60/.test(await page.locator('[data-part="lines:quote_lines"]').innerText()),'the line is not there')
})
await step('changing it, with one line more',async page=>{
 await page.goto(quote)
 await page.getByRole('link',{name:'Edit',exact:true}).click()
 const form=page.locator('form.drawn-form'),before=await form.locator('[data-line]:not([data-spare])').count()
 await form.getByRole('button',{name:'Add line'}).click()
 want(await form.locator('[data-line]').count()>before,'no line is added')
 await fill(page,form,{'quote_lines[0][qul_quantity]':'4'})
 // The line without a product goes again.
 const lines=await form.locator('[data-line]').count()
 await form.locator('[data-line]').last().locator('[data-remove-line]').click()
 want(await form.locator('[data-line]').count()<lines,'the line stays')
 done(await send(page,form))
 await page.waitForURL(/\/quotes\/\d+$/)
 want(/80/.test(await page.locator('[data-part="lines:quote_lines"]').innerText()),'the change is not there')
})
await step('a button on a record',async page=>{
 await page.goto(quote)
 const form=page.locator('form[action="/api/actions/send_quote"]')
 want(await open(page,form),'there is no way to the button')
 await fill(page,form)
 done(await send(page,form))
 await page.waitForFunction(()=>!document.querySelector('form[action="/api/actions/send_quote"]'))
})
await step('changing one field where it stands',async page=>{
 await page.goto(site+'/app/projects/1')
 const edit=page.locator('[data-name="prj_name"] [data-edit-field]')
 await edit.click()
 const box=page.locator('[data-name="prj_name"] input[name=prj_name]')
 await box.fill('A name from the page');await box.press('Enter')
 await page.waitForFunction(()=>document.querySelector('h1').textContent.includes('A name from the page'))
})
await step('several records at once',async page=>{
 await page.goto(site+'/app/projects')
 // A closed project cannot be changed, so take two that can.
 const able=page.locator('[data-pick][data-runs~="-change"]'),both=(await able.evaluateAll(list=>list.map(x=>x.value.split(':')[0]))).slice(0,2)
 await able.nth(0).check();await able.nth(1).check()
 want(/2/.test(await page.locator('[data-selected]').innerText()),'two are not selected')
 const form=page.locator('#each-change')
 want(await open(page,form),'there is no way to the change')
 await form.locator('[data-change-field]').selectOption('prj_note')
 await form.locator('[data-change-value] [name=prj_note]').fill('Both at once')
 done(await send(page,form))
 for(const id of both){await page.goto(`${site}/app/projects/${id}`);await page.getByText('Both at once').first().waitFor()}
})
await step('writing in the discussion',async page=>{
 await page.goto(quote)
 const form=page.locator('#discussion form')
 await form.locator('textarea').fill('Is this the last price?')
 done(await send(page,form))
 await page.waitForFunction(()=>document.querySelector('#discussion article')?.textContent.includes('last price'))
})
await step('searching, sorting and a view',async page=>{
 await page.goto(site+'/app/quotes')
 const all=await page.locator('tbody tr').count()
 await page.getByRole('searchbox').fill('no such quotation');await page.keyboard.press('Enter')
 await page.getByText('Nothing matches.').waitFor()
 await page.getByRole('link',{name:'Show all'}).click()
 await page.waitForFunction(n=>document.querySelectorAll('tbody tr').length===n,all)
 await page.locator('th a').first().click()
 await page.locator('th[aria-sort]').waitFor()
 await page.locator('.drawn-views a').nth(1).click()
 await page.locator('.drawn-views a[aria-current]').filter({hasNotText:'All'}).waitFor()
})
for(const [name,options] of [['a phone',{viewport:{width:375,height:760}}],['a phone in Dutch',{viewport:{width:375,height:760},locale:'nl-NL'}],['Arabic, from right to left',{locale:'ar'}],['the dark',{colorScheme:'dark'}]])await step('every page on '+name,async page=>{
 for(const path of ['quotes','quotes?new=yes',new URL(quote).pathname.replace('/app/',''),new URL(quote).pathname.replace('/app/','')+'?edit=yes','projects','projects/1','outputs/1']){
  const x=await page.goto(`${site}/app/${path}`);want(x.ok(),`${path} gives ${x.status()}`)
  await page.waitForTimeout(150);await fits(page)
 }
},options)
await browser.close()
if(server){server.kill();await once(server,'exit')}
await rm(work,{recursive:true,force:true})
if(problems.length){console.log(problems.join('\n'));process.exit(1)}
