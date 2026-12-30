// Sends every form of the operator desk in a browser, once as operations and
// once as support. TestDeskInBrowser starts the server and runs this. A form
// that this does not know is an error. SHOTS names a directory for pictures.
import {createRequire} from 'node:module'
import {join} from 'node:path'

const {chromium,webkit}=createRequire(process.env.PLAYWRIGHT||import.meta.url)('playwright-core')
const [port]=process.argv.slice(2),desk=`http://localhost:${port}`,north=`http://127.0.0.1:${port}`
const browser=process.env.WEBKIT?await webkit.launch({executablePath:process.env.WEBKIT}):await chromium.launch({...process.env.CHROME?{executablePath:process.env.CHROME}:{channel:'chrome'},args:['--no-sandbox']})
const person=async(login,secret,origin,size={width:1360,height:900})=>{
 const context=await browser.newContext({viewport:size})
 await context.route(url=>url.origin===origin,route=>route.continue({headers:{...route.request().headers(),authorization:'Basic '+Buffer.from(login+':'+secret).toString('base64')}}))
 return context.newPage()
}
const check=(ok,text)=>{if(!ok)throw new Error(text)}
const shot=async(page,name)=>{if(process.env.SHOTS)await page.screenshot({path:join(process.env.SHOTS,name+'.png'),fullPage:true})}
const known=new Set(['/rollout','/pause','/workspace','/support','/visits']),sent=new Set
const forms=async page=>{for(const to of await page.locator('form').evaluateAll(all=>all.map(f=>f.getAttribute('action'))))check(known.has(to),'nobody tests the form '+to)}
// send fills in one form, sends it, and reads the page that comes back.
const send=async(page,form,values,expect)=>{
 for(const [name,value]of Object.entries(values))await form.locator(`[name=${name}]`).fill(value)
 const to=await form.getAttribute('action')
 const [answer]=await Promise.all([page.waitForResponse(r=>r.request().method()==='POST'),form.locator('button').click()])
 check(answer.status()===200,`${to} answers ${answer.status()}: ${await answer.text().catch(()=>'')}`)
 await page.getByText(expect).first().waitFor();sent.add(to)
}
try{
 const olga=await person('olga','olga'.repeat(6),desk)
 const home=async()=>{await olga.goto(desk+'/');await forms(olga)}
 await home();await shot(olga,'desk-operations')
 const small=await person('olga','olga'.repeat(6),desk,{width:390,height:844});await small.goto(desk+'/');await shot(small,'desk-phone')
 check(await small.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'the desk is wider than a phone')
 // A page behind another one draws nothing, and a click waits for that.
 await small.context().close()
 const open=async summary=>{const box=olga.locator('details',{has:olga.locator('summary',{hasText:summary})});await box.locator('summary').click();return box}

 let box=await open('Stop · harbor')
 // A wrong word does not leave the page.
 await box.locator('[name=confirm]').fill('quay');await box.locator('button').click()
 check(await box.locator('[name=confirm]').evaluate(e=>!e.validity.valid),'a wrong word is taken')
 await shot(olga,'desk-stop');await send(olga,box.locator('form'),{confirm:'harbor'},'harbor is stopped')
 await home();await send(olga,(await open('Start · harbor')).locator('form'),{confirm:'harbor'},'harbor is open again')
 await home();await send(olga,(await open('Make again · pier')).locator('form'),{confirm:'pier'},'pier is being made again')
 await home();await send(olga,(await open('Controls · south')).locator('form[action="/rollout"]').first(),{percent:'40'},'applied')
 await home();await send(olga,(await open('Controls · north')).locator('form[action="/pause"]'),{confirm:'pause'},'Automation paused')
 await home();await olga.getByText('Automation paused').first().waitFor();await shot(olga,'desk-after')

 // An administrator lets support read one record, and support answers.
 const alex=await person('alex','alex',north)
 await alex.goto(north+'/platform/access')
 const grant=alex.locator('form:has([value=grant])')
 await grant.locator('[name=operator]').fill('helen');await grant.locator('[name=ticket]').fill('case-9');await grant.locator('[name=resource]').selectOption('accounts');await grant.locator('[name=record]').fill('1')
 await grant.locator('[value=grant]').click();await alex.getByText('#1 · helen').waitFor()
 const helen=await person('helen','helen'.repeat(5),desk)
 await helen.goto(desk+'/');await forms(helen);await shot(helen,'desk-support')
 await send(helen,helen.locator('form:has([value=north])').first(),{grant:'1'},'case-9')
 await forms(helen);await helen.locator('[name=reply]').selectOption({index:1});await send(helen,helen.locator('form'),{},'Case updates')
 await helen.goto(desk+'/visits?tenant=north');await forms(helen)
 await send(helen,helen.locator('form:has([value=ask])'),{ticket:'case-9',reason:'An order looks wrong',minutes:'30'},'Withdraw')
 await send(helen,helen.locator('form:has([value=leave])'),{},'ended')
 for(const to of known)check(sent.has(to),'this did not send '+to)
 console.log('every form of the desk works')
}finally{await browser.close()}
