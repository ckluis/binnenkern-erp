// Every form that a person can reach is filled in and sent in a real browser:
// by clicking, typing and choosing, as a person does. The tests in Go send the
// same values straight to the server, and so cannot see that a button does
// nothing. Three things run beside each other on one demo:
//
//   steps    the main step of each module, with its result (steps.mjs)
//   records  each form for a new record, which has to be saved
//   buttons  each action on a page, which has to be done or refused with a
//            reason that the person can read
//
// The forms are found by following the links of the app, so a new module takes
// part by itself. An error in a script fails the test wherever it happens.
//
//   go build -o /tmp/binnenkern github.com/ckluis/binnenkern/cmd/binnenkern
//   npm install --no-save playwright-core
//   node tests/forms.mjs /tmp/binnenkern [only what has this in its name]
//
// CHROME names another browser than the installed Chrome, WEBKIT tests with a
// WebKit instead, PAGES how many pages work beside each other, and SHOTS a
// directory for a picture of each failure. PORT names another port than 8394.
import {execFileSync,spawn} from 'node:child_process'
import {randomUUID} from 'node:crypto'
import {once} from 'node:events'
import {cp,mkdir,mkdtemp,rm,writeFile} from 'node:fs/promises'
import {createRequire} from 'node:module'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {fill,open,send,touch} from './filling.mjs'
import {steps} from './steps.mjs'
import {values} from './values.mjs'

const {chromium,webkit}=createRequire(process.env.PLAYWRIGHT||import.meta.url)('playwright-core')
const [binary,only='']=process.argv.slice(2),port=Number(process.env.PORT)||8394,site=`http://localhost:${port}`,secret=randomUUID()
const work=await mkdtemp(join(tmpdir(),'forms-'))
await cp('app',join(work,'app'),{recursive:true,filter:x=>!x.endsWith('.data')})
const headers={Authorization:'Bearer '+secret},other=randomUUID()
await writeFile(join(work,'people.json'),JSON.stringify([{Login:'admin',User:1,Role:'admin',secret},{Login:'buyer',User:3,Role:'buyer',secret:other}]),{mode:0o600})
// A stand-in for Stripe, so that customers can pay, and for the bank that
// publishes exchange rates. No test asks the real ones.
const till=port-1;execFileSync('go',['build','-o',join(work,'standin'),'./tests/standin/serve'])
await writeFile(join(work,'pay.json'),JSON.stringify({stripe:`http://127.0.0.1:${till}`}))
// A list of add-ons that somebody else made and signed.
await mkdir(join(work,'others'))
await writeFile(join(work,'others','tools.json'),JSON.stringify({addon:'tools',name:'Tool room',version:1,author:'Ada',about:'Who has which tool.',lists:[{key:'tools',name:'Tools',icon:'asset',roles:{fulfillment:'write'}}],fields:[{key:'number',on:'tools',label:'Number on it',kind:'text',required:true,unique:true}]}))
execFileSync(binary,['market','key',join(work,'maker')]);execFileSync(binary,['market','sign','-key',join(work,'maker'),'-name','Friends',join(work,'others')])
await writeFile(join(work,'market.json'),JSON.stringify({From:join(work,'others','index.json')}))
const standin=spawn(join(work,'standin'),[String(till)],{stdio:'ignore'})
const server=spawn(binary,['-app',join(work,'app'),'-port',String(port)],{env:{...process.env,BINNENKERN_IDENTITIES:join(work,'people.json'),BINNENKERN_PAYMENT_ADDRESSES:join(work,'pay.json'),BINNENKERN_MARKET:join(work,'market.json'),BINNENKERN_RATES_ADDRESS:`http://127.0.0.1:${till}/bank/`},stdio:['ignore','ignore','inherit']})
for(let i=0;;i++){
 try{await fetch(site+'/app/home');break}catch{if(i>150)throw new Error('the server does not start');await new Promise(r=>setTimeout(r,200))}
}
const browser=process.env.WEBKIT?await webkit.launch({executablePath:process.env.WEBKIT}):await chromium.launch({...process.env.CHROME?{executablePath:process.env.CHROME}:{channel:'chrome'},args:['--no-sandbox']})

const failed=[],refused=[],gone=[],again=[];let sent=0
const plain=text=>text.replace(/&amp;/g,'&').replace(/&#34;|&quot;/g,'"').replace(/&#39;/g,"'")
// Forms that send to the same address differ by their name or their look.
// Notes, talk and sharing are the same on every record.
const kindOf=get=>((get('action')||'')+' '+(get('id')||get('class')||'')).replace(/\d+/g,'N').trim().replace(/^\S+ note$/,'- note').replace(/ (talk|share)-\w+-N/,' $1-N')
// Follow the links from the first page. Of each kind of page a few are enough.
async function look(){
 const pages=new Map,seen=new Set(['/app/home']),kinds=new Map,creates=new Map,actions=new Map
 let todo=['/app/home']
 while(todo.length){
  const now=todo;todo=[]
  await Promise.all([1,2,3,4,5,6].map(async()=>{
   while(now.length){
    const path=now.shift(),answer=await fetch(site+path,{headers,redirect:'follow'})
    if(!(answer.headers.get('content-type')||'').includes('html'))continue
    const html=await answer.text();pages.set(path,answer.status)
    for(const [,href] of html.matchAll(/href="([^"]*)"/g)){
     const to=plain(href).split('#')[0],kind=to.replace(/\/\d+/g,'/N'),create=/^\/app\/create\?resource=(\w+)/.exec(to)
     if(create){if(!creates.has(create[1]))creates.set(create[1],to);continue}
     if(!to.startsWith('/app/')||to.includes('?')||seen.has(to)||(kinds.get(kind)||0)>=5)continue
     seen.add(to);kinds.set(kind,(kinds.get(kind)||0)+1);todo.push(to)
    }
    for(const [,tag] of html.matchAll(/<form([^>]*)>/g)){
     if(!/ method="post"/.test(tag))continue
     const kind=kindOf(name=>{const x=new RegExp(' '+name+'="([^"]*)"').exec(tag);return x&&plain(x[1])})
     if(!actions.has(kind))actions.set(kind,new Set)
     actions.get(kind).add(path)
    }
   }
  }))
 }
 return {pages,creates,actions}
}

// A page of somebody else, for what one person cannot do alone.
const colleague=async()=>{const page=await(await browser.newContext({viewport:{width:1280,height:900},extraHTTPHeaders:{Authorization:'Bearer '+other}})).newPage();page.setDefaultTimeout(10000);return page}
// WebKit reports a question that the page itself no longer needs as an error.
const real=text=>!/due to access control checks/.test(text)

// One browser window does one job after the other, each on its own page. A page
// that stops answering costs a minute, and says which form it was.
async function worker(jobs){
 const context=await browser.newContext({viewport:{width:1280,height:900},extraHTTPHeaders:headers,acceptDownloads:true})
 while(jobs.length){
  const chain=[jobs.shift()].flat()
  for(const job of chain){
   const page=await context.newPage(),errors=[],began=Date.now()
   page.setDefaultTimeout(10000)
   page.on('pageerror',e=>real(e.message)&&errors.push(e.message));page.on('dialog',d=>d.accept().catch(()=>{}))
   let problem='',timer
   const late=new Promise((_,no)=>timer=setTimeout(()=>no(new Error('it does not end within a minute')),60000))
   try{const work=job.run(page);work.catch(()=>{});await Promise.race([work,late])}catch(e){problem=e.message.split('\n').slice(0,4).join(' ')}
   clearTimeout(timer)
   if(problem&&process.env.SHOTS)await page.screenshot({path:join(process.env.SHOTS,job.name.replace(/\W+/g,'-')+'.png')}).catch(()=>{})
   // Two people at the same record can get in each other's way, so what goes
   // wrong gets a second chance by itself. An error in a script does not.
   if(errors.length)problem=`a script fails: ${[...new Set(errors)].join('; ')}. ${problem}`
   else if(problem&&!job.second){again.push({...job,second:true});console.log('AGAIN',job.name,problem);problem=''}
   if(problem)failed.push(`${job.name}: ${problem}`)
   if(process.env.TELL||problem)console.log(problem?'FAIL':'ok',job.name,((Date.now()-began)/1000).toFixed(1)+'s',problem)
   await Promise.race([page.close(),new Promise(r=>setTimeout(r,5000))])
  }
 }
 await context.close()
}

const record=(route,path)=>({name:'record '+route,async run(page){
 await page.goto(site+path)
 const form=page.locator(`form[data-create=yes][action$="/actions/${route}"]:not([popover] form)`).first()
 await fill(page,form,values[route]?.()||{})
 const at=page.url(),{status,said}=await send(page,form)
 sent++
 if(status>=300)throw new Error('it was not saved: '+said)
 await page.waitForURL(url=>url.href!==at)
}})

// What ends a record comes after what still needs it.
const last=/\/(cancel|close|end|drop|remove|withdraw|retire|scrap|lose|decline|undo|complete|turn_down|skip|expire|reject|let_end|delete)/
// These need something from outside, or end the work of the other forms.
const never=/^\/api\/(assistant|attachments|layouts|print-designs|print-logo|language|companies)|^\/login|\/actions\/article_uses|^\/actions\/accounts edit-accounts$/
// Another page changed the same record in between, which is no fault of a form.
const changed='somebody else changed the record'
const button=(kind,places)=>({name:'form '+kind,async run(page){
 const action=kind.split(' ')[0],name=action.split('/').filter(x=>x!=='N'&&x!=='each').at(-1)
 let form
 for(const at of places){
  await page.goto(site+at)
  const right=(await page.locator('form[method=post]').evaluateAll(l=>l.map(f=>['action','id','class'].map(x=>f.getAttribute(x))))).findIndex(([action,id,look])=>kindOf(x=>({action,id,class:look})[x])===kind)
  if(right>=0){form=page.locator('form[method=post]').nth(right);break}
 }
 // An earlier step can have ended this one.
 if(!form)return void gone.push(kind)
 const each=await form.getAttribute('data-each')
 if(each){
  const rows=page.locator(`[data-pick][data-runs~="${each}"]:not(:disabled)`)
  if(!await rows.count())return void gone.push(kind+' (no row)')
  await rows.first().check()
 }
 if(!await open(page,form))return void gone.push(kind+' (no way to it)')
 await fill(page,form,kind.startsWith('/api/actions/')&&values[name]?.()||{})
 if(!await form.locator('button:not([type=button]):not([type=reset])').filter({visible:true}).count()&&!await touch(page,form))return void gone.push(kind+' (no button)')
 const {status,said}=await send(page,form)
 if(status>=500)throw new Error('the server fails: '+said)
 if(status===409&&!this.second)throw new Error(changed)
 sent++
 if(status>=300){if(!said)throw new Error('it was refused, and nobody can see why');refused.push(`${kind} ${page.url().slice(site.length)}: ${said}`)}
}})

try{
 const began=Date.now(),after=()=>((Date.now()-began)/1000).toFixed(0)+'s'
 const all=async(jobs,n)=>Promise.all(Array.from({length:n},()=>worker(jobs)))
 const run=async jobs=>{await all(jobs.map(x=>[x].flat().filter(x=>x.name.includes(only))),Number(process.env.PAGES)||4);await all(again.splice(0),1)}
 // The steps come first, as long as the demo is as it was.
 const main=steps(site,headers,colleague);await run(main);console.log(`${main.length} steps after ${after()}`)
 if(process.env.PART!=='steps'){
  const {pages,creates,actions}=await look()
  for(const [path,status] of pages)if(status>=400)failed.push(`the link to ${path} gives ${status}`)
  console.log(`${pages.size} pages, ${creates.size} forms for a new record and ${actions.size} other forms after ${after()}`)
  await run([...creates].map(([route,path])=>record(route,path)));console.log(`the records after ${after()}`)
  const places=new Map
  for(const [kind,on] of [...actions].sort((a,b)=>last.test(a[0])-last.test(b[0]))){
   if(never.test(kind))continue
   const [first,...others]=on
   if(!places.has(first))places.set(first,[])
   places.get(first).push(button(kind,[first,...others]))
  }
  if(process.env.PART!=='records')await run([...places.values()])
  console.log(`${sent} forms after ${after()}, of which ${refused.length} were refused with a reason and ${gone.length} had no turn`)
  if(process.env.TELL)console.log('REFUSED\n'+refused.join('\n')+'\nGONE\n'+gone.join('\n'))
  // When this finds little, it looks in the wrong place.
  if(!only&&!process.env.PART&&sent<350)failed.push(`only ${sent} forms were sent`)
 }
}finally{
 await browser.close()
 const end=once(server,'exit');server.kill();standin.kill();await end
 await rm(work,{recursive:true,force:true})
}
if(failed.length){console.log(`\n${failed.length} failed:\n${failed.join('\n')}`);process.exit(1)}
