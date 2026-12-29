// The assistant beside the work, in a real browser. A small server stands in for
// OpenRouter, so this asks no language model and costs nothing. An answer has to
// grow while it is written, stay when the page changes, and stop when somebody
// stops it. A change is on the page as soon as it is approved.
//
//   go build -o /tmp/binnenkern github.com/ckluis/binnenkern/cmd/binnenkern
//   npm install --no-save playwright-core
//   node tests/assistant.mjs /tmp/binnenkern
//
// CHROME names another browser than the installed Chrome, WEBKIT tests with a
// WebKit instead, and SHOTS a directory for pictures.
import {spawn} from 'node:child_process'
import {randomUUID} from 'node:crypto'
import {once} from 'node:events'
import {cp,mkdtemp,rm,writeFile} from 'node:fs/promises'
import {createServer} from 'node:http'
import {createRequire} from 'node:module'
import {tmpdir} from 'node:os'
import {join} from 'node:path'

const {chromium,webkit}=createRequire(process.env.PLAYWRIGHT||import.meta.url)('playwright-core')
const port=8395,site=`http://localhost:${port}`,secret=randomUUID(),work=await mkdtemp(join(tmpdir(),'assistant-'))
const headers={Authorization:'Bearer '+secret}

// The next answer is what play says. A part that is a function is waited for.
const model={asked:[],left:0,play:[],cost:.01}
const provider=createServer(async(req,res)=>{
 if(req.url.endsWith('/models/user')){
  res.setHeader('Content-Type','application/json')
  return res.end(JSON.stringify({data:[{id:'anthropic/claude-sonnet-5.6',name:'Claude Sonnet 5.6',pricing:{prompt:'0.000003',completion:'0.000015'},supported_parameters:['tools']}]}))
 }
 let body='';for await(const x of req)body+=x
 const said=JSON.parse(body).messages.at(-1);model.asked.push(typeof said.content==='string'?said.content:said.content.map(x=>x.text).join(''))
 const parts=model.play.shift()||['I do not know.'];let open=true
 res.on('close',()=>{if(!res.writableEnded){open=false;model.left++}})
 res.writeHead(200,{'Content-Type':'text/event-stream'})
 const tell=x=>open&&res.write(`data: ${JSON.stringify(x)}\n\n`)
 let finish='stop'
 for(const part of parts){
  if(typeof part==='function')await part()
  else if(typeof part==='string')tell({choices:[{delta:{content:part}}]})
  else{finish='tool_calls';tell({choices:[{delta:{tool_calls:[{index:0,id:randomUUID(),type:'function',function:{name:part.name,arguments:JSON.stringify(part.in)}}]}}]})}
 }
 tell({choices:[{delta:{},finish_reason:finish}]});tell({choices:[],usage:{prompt_tokens:100,completion_tokens:20,cost:model.cost}})
 if(open)res.end('data: [DONE]\n\n')
}).listen(0,'127.0.0.1')
await once(provider,'listening')
// hold is a part that waits until it is let go.
const hold=()=>{let go;const wait=new Promise(r=>go=r);return Object.assign(()=>wait,{go})}

await cp('app',join(work,'app'),{recursive:true,filter:x=>!x.endsWith('.data')})
await writeFile(join(work,'people.json'),JSON.stringify([{Login:'admin',User:1,Role:'admin',secret}]),{mode:0o600})
await writeFile(join(work,'models.json'),JSON.stringify({openrouter:`http://127.0.0.1:${provider.address().port}`}),{mode:0o600})
const server=spawn(process.argv[2],['-app',join(work,'app'),'-port',String(port)],{env:{...process.env,BINNENKERN_RATES_ADDRESS:'http://127.0.0.1:1/',BINNENKERN_IDENTITIES:join(work,'people.json'),BINNENKERN_MODEL_ADDRESSES:join(work,'models.json')},stdio:['ignore','ignore','inherit']})
for(let i=0;;i++){
 try{await fetch(site+'/app/home');break}catch{if(i>150)throw new Error('the server does not start');await new Promise(r=>setTimeout(r,200))}
}
const api=async(path,body,method='POST')=>{
 const form=body instanceof URLSearchParams,res=await fetch(site+path,{method:body?method:'GET',headers:{...headers,Accept:'application/json',...body&&!form?{'Content-Type':'application/json'}:{}},body:!body||form?body:JSON.stringify(body)})
 const text=await res.text()
 if(!res.ok)throw new Error(`${path}: ${res.status} ${text}`)
 return JSON.parse(text)
}
const browser=process.env.WEBKIT?await webkit.launch({executablePath:process.env.WEBKIT}):await chromium.launch({...process.env.CHROME?{executablePath:process.env.CHROME}:{channel:'chrome'},args:['--no-sandbox']})
let step='connect',page
const errors=[],want=(ok,what)=>{if(!ok)throw new Error(what)}
try{
 await api('/api/assistant/connection',new URLSearchParams({do:'key',provider:'openrouter',key:'not-a-real-key'}))
 const budget=async n=>{const x=(await api('/api/assistant_limits'))[0];return api('/api/assistant_limits'+(x?'/'+x.asl_id:''),{...x?{asl_version:x.asl_version}:{},asl_budget:n},x?'PATCH':'POST')}
 await budget(5)
 const context=await browser.newContext({viewport:{width:1280,height:900},extraHTTPHeaders:headers})
 page=await context.newPage();page.setDefaultTimeout(15000)
 // WebKit reports a question that the page itself no longer needs as an error.
 page.on('pageerror',e=>/due to access control checks/.test(e.message)||errors.push(e.message))
 const shot=name=>process.env.SHOTS&&page.screenshot({path:join(process.env.SHOTS,'assistant-'+name+'.png')})
 const panel=page.frameLocator('aside.bk-helper iframe'),keys=await page.evaluate(()=>/Mac|iP/.test(navigator.platform)?'Meta':'Control')
 const ask=async text=>{const box=panel.locator('textarea[name=text]');await box.fill(text);await box.press('Enter')}
 const {tsk_id:id,tsk_version}=(await api('/api/tasks')).find(x=>!x.tsk_done)

 // The first question is asked before the scripts of the panel are there.
 const late=/\/live\.js/;await page.route(late,async r=>{if(r.request().frame()!==page.mainFrame())await new Promise(d=>setTimeout(d,2000));await r.continue()})
 step='open';await page.goto(site+'/app/orders');await page.keyboard.press(keys+'+j')
 await panel.locator('textarea[name=text]').waitFor();await shot('open')

 step='grow';let more=hold();model.play=[['Four orders ',more,'are waiting.']];await ask('Which orders are waiting?')
 const growing=panel.locator('[data-answering]')
 await growing.filter({hasText:'Four orders'}).waitFor();want(!(await growing.innerText()).includes('are waiting'),'the whole answer is there before it was written')
 want(/On the screen now: .*rders/.test(model.asked.at(-1)),'the model does not hear what is on the screen: '+model.asked.at(-1))
 await shot('grow')

 step='another page';await page.getByRole('link',{name:'Documents',exact:true}).click();await page.waitForURL(/\/documents/)
 await panel.locator('.asked').filter({hasText:'Which orders are waiting?'}).waitFor();more.go()
 await panel.locator('.answered:not([data-answering])').filter({hasText:'Four orders are waiting.'}).waitFor()
 await page.unroute(late)

 step='change';await page.goto(site+'/app/tasks/'+id)
 model.play=[[{name:'change',in:{name:'update_tasks',in:{tsk_id:id,tsk_version,tsk_name:'Call the harbor'}}}],['It is done.']]
 await ask('Rename this task');const card=panel.locator('.wouldchange');await card.locator('button[value=approve]').waitFor()
 want((await api('/api/tasks/'+id)).tsk_version===tsk_version,'the task changed before anybody approved it');await shot('change')
 await page.evaluate(()=>window.stayed=true)
 await card.locator('button[value=approve]').click();await panel.locator('.answered').filter({hasText:'It is done.'}).waitFor()
 await page.locator('#app').getByText('Call the harbor').first().waitFor()
 want(await page.evaluate(()=>window.stayed),'the page was loaded again');await shot('changed')

 step='stop';more=hold();model.play=[['This takes ',more,'long.']];await ask('Tell me everything')
 await growing.filter({hasText:'This takes'}).waitFor();await panel.locator('button[value=stop]').click()
 await panel.locator('textarea[name=text]').waitFor()
 for(let i=0;!model.left;i++){want(i<50,'the provider goes on writing');await page.waitForTimeout(100)}
 more.go()

 step='budget';model.cost=9;model.play=[['That was expensive.']];await ask('One more')
 await panel.locator('.answered').filter({hasText:'That was expensive.'}).waitFor()
 await panel.getByText('The budget of this month is used up.').waitFor();want(!await panel.locator('textarea[name=text]').count(),'one can still ask');await panel.getByRole('link',{name:'Raise it'}).waitFor();await shot('budget')
 model.cost=.01;await budget(50);await panel.locator('textarea[name=text]').waitFor()

 step='Dutch';await api('/api/language',new URLSearchParams({language:'nl-NL'}))
 await page.goto(site+'/app/orders');await panel.locator('textarea[name=text]').waitFor()
 model.play=[['Er wachten ','vier orders.']];await ask('Welke orders wachten er?')
 await panel.locator('.answered').filter({hasText:'Er wachten vier orders.'}).waitFor()
 want(model.asked.at(-1).startsWith('Welke orders wachten er?'),'the question changed: '+model.asked.at(-1))
 want(/\bVragen?\b/.test(await panel.locator('.composer').innerText()),'the panel is not in Dutch');want(/taak wijzigen/i.test(await panel.locator('.wouldchange').innerText()),'the change is not in Dutch');await shot('dutch')

 step='close';await page.keyboard.press(keys+'+j');await page.locator('aside.bk-helper').waitFor({state:'detached'})
 want(!errors.length,'a script fails: '+errors.join('; '))
 console.log('the assistant beside the work: all steps are right')
}catch(e){
 if(process.env.SHOTS&&page)await page.screenshot({path:join(process.env.SHOTS,'assistant-failed.png')}).catch(()=>{})
 console.log(`FAIL ${step}: ${e.message}\nThe model heard last: ${model.asked.at(-1)}${errors.length?' '+errors.join('; '):''}`);process.exitCode=1
}finally{
 await browser.close()
 const end=once(server,'exit');server.kill();await end
 provider.close();provider.closeAllConnections()
 await rm(work,{recursive:true,force:true})
}
