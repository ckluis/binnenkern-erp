// Two browsers with a test microphone, camera and screen call each other. They
// have to hear and see each other, also after the server was started again. A
// guest joins from the link in the invitation, through the way for networks that
// allow only websites. This needs openssl for a certificate.
//
//   go build -o /tmp/binnenkern github.com/ckluis/binnenkern/cmd/binnenkern
//   npm install --no-save playwright-core
//   node tests/calls.mjs /tmp/binnenkern
//
// CHROME names another browser than the installed Chrome.
import {chromium} from 'playwright-core'
import {execFileSync,spawn} from 'node:child_process'
import {once} from 'node:events'
import {cp,mkdir,mkdtemp,readdir,readFile,rm,writeFile} from 'node:fs/promises'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {randomUUID} from 'node:crypto'

const work=await mkdtemp(join(tmpdir(),'calls-')),port=8391,site=`http://localhost:${port}/app`
const people=[['Alex',1,'admin'],['Maya',2,'fulfillment'],['Sam',3,'buyer']].map(([name,User,Role])=>({name,User,Role,Login:Role,secret:randomUUID()}))
await cp('app',join(work,'app'),{recursive:true,filter:x=>!x.endsWith('.data')})
await writeFile(join(work,'people.json'),JSON.stringify(people.map(({Login,User,Role,secret})=>({Login,User,Role,secret}))),{mode:0o600})
await mkdir(join(work,'mail'));await writeFile(join(work,'mail.json'),JSON.stringify({folder:join(work,'mail'),from:'test@example.com'}),{mode:0o600})
execFileSync('openssl',['req','-x509','-newkey','rsa:2048','-nodes','-days','2','-subj','/CN=localhost','-addext','subjectAltName=DNS:localhost','-keyout',join(work,'key.pem'),'-out',join(work,'cert.pem')],{stdio:'ignore'})
let server
async function start(){
 server=spawn(process.argv[2],['-app',join(work,'app'),'-port',String(port)],{env:{...process.env,BINNENKERN_CALLS:'8392',BINNENKERN_CALLS_RELAY:'localhost:8393',BINNENKERN_CALLS_RELAY_CERTIFICATE:join(work,'cert.pem'),BINNENKERN_CALLS_RELAY_KEY:join(work,'key.pem'),BINNENKERN_ADDRESS:`http://localhost:${port}`,BINNENKERN_MAIL:join(work,'mail.json'),BINNENKERN_IDENTITIES:join(work,'people.json')},stdio:['ignore','inherit','inherit']})
 for(let i=0;i<100;i++){
  try{await fetch(site+'/home');return}catch{await new Promise(r=>setTimeout(r,200))}
 }
 throw new Error('the server does not start')
}
async function stop(){const gone=once(server,'exit');server.kill();await gone}

const args=['--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream','--auto-select-desktop-capture-source=Entire','--ignore-certificate-errors','--no-sandbox']
const browser=await chromium.launch(process.env.CHROME?{executablePath:process.env.CHROME,args}:{channel:'chrome',args})
let step='start'
const pages=[],errors=[]
try{
 await start()
 for(const p of people){
  const c=await browser.newContext({viewport:{width:1280,height:800},permissions:['microphone','camera'],extraHTTPHeaders:{Authorization:'Bearer '+p.secret}}),page=await c.newPage()
  page.on('pageerror',e=>errors.push(p.name+': '+e.message));page.setDefaultTimeout(30000);pages.push(page)
  await c.addInitScript(()=>{const Line=RTCPeerConnection;window.lines=[];window.RTCPeerConnection=class extends Line{constructor(...x){super(...x);lines.push(this)}}})
 }
 const [alex,maya,sam]=pages
 const on=(page,what)=>page.waitForSelector(`${what}[aria-pressed=true]`)
 // A picture that moves, and a sound that is heard.
 const sees=async(page,name,kind='camera')=>{
  const at=`.calltiles figure[data-kind=${kind}]:has-text("${name}")`
  await page.waitForFunction(at=>{const f=[...document.querySelectorAll('.calltiles figure')].find(f=>f.dataset.kind===at[1]&&f.innerText.includes(at[0])),v=f?.querySelector('video');return f?.hasAttribute('data-seen')&&v.videoWidth>0&&v.currentTime>.5},[name,kind])
  return page.locator(at)
 }
 const heard=async()=>{let n=0;for(const x of (await lines.at(-1).getStats()).values())if(x.type==='inbound-rtp'&&x.kind==='audio')n+=x.totalAudioEnergy||0;return n}
 const hears=async(page,name)=>{
  const before=await page.evaluate(heard)
  for(let i=0;await page.evaluate(heard)<=before;i++){if(i>60)throw new Error(name+' cannot be heard');await page.waitForTimeout(500)}
  await page.waitForSelector(`.calltiles figure[data-speaking]:has-text("${name}")`)
 }

 step='begin';await maya.goto(site+'/home');await sam.goto(site+'/home')
 await alex.goto(site+'/channels/1');const [,call]=await Promise.all([alex.click('.chathead a[target=call]'),alex.waitForEvent('popup')])
 pages[0]=call;call.on('pageerror',e=>errors.push('Alex: '+e.message))
 await on(call,'.callself [data-call-do=mic]');await call.click('.callself [data-call-do=camera]');await on(call,'.callself [data-call-do=camera]')
 await call.click('[data-call-do=join]');await call.waitForSelector('[data-call][data-state=in]');await call.waitForSelector('[data-call-alone]:visible')

 step='ring'
 const [mayas]=await Promise.all([maya.waitForEvent('popup'),maya.click('.callcards a:has-text("Join")')])
 mayas.on('pageerror',e=>errors.push('Maya: '+e.message))
 await on(mayas,'.callself [data-call-do=mic]');await mayas.click('.callself [data-call-do=camera]');await on(mayas,'.callself [data-call-do=camera]')
 await mayas.click('[data-call-do=join]');await mayas.waitForSelector('[data-call][data-state=in]')
 step='see';await sees(call,'Maya');await sees(mayas,'Alex')
 step='hear';await hears(call,'Maya');await hears(mayas,'Alex')

 step='mute';await mayas.click('footer [data-call-do=mic]');await call.waitForSelector('.calltiles figure[data-silent]:has-text("Maya")')
 await mayas.click('footer [data-call-do=mic]');await call.waitForSelector('.calltiles figure:not([data-silent]):has-text("Maya")')

 step='third';await sam.goto(site+'/call?about=channels/1');await on(sam,'.callself [data-call-do=mic]');await sam.click('[data-call-do=join]')
 await sees(sam,'Alex');await sees(sam,'Maya');await hears(sam,'Maya')
 step='screen';await mayas.click('footer [data-call-do=screen]');await sees(call,'Maya','screen');await sees(sam,'Maya','screen')
 if(!await call.isDisabled('footer [data-call-do=screen]'))throw new Error('two people can show a screen')
 await mayas.click('footer [data-call-do=screen]');await call.waitForSelector('.calltiles figure[data-kind=screen]',{state:'detached'})

 step='leave';await sam.click('footer [data-call-do=leave]');await sam.waitForSelector('[data-call][data-state=left]')
 await call.waitForSelector('.calltiles figure:has-text("Sam")',{state:'detached'})

 step='restart';await stop();await call.waitForSelector('[data-call][data-state=back]');await start()
 await call.waitForSelector('[data-call][data-state=in]');await mayas.waitForSelector('[data-call][data-state=in]')
 await sees(call,'Maya');await sees(mayas,'Alex');await hears(call,'Maya')

 step='end';await call.click('footer [data-call-do=leave]');await mayas.click('footer [data-call-do=leave]')
 await maya.waitForSelector('.callcards section',{state:'detached'})
 step='invite';const soon=n=>new Date(Date.now()+n*60e3).toISOString().slice(0,16)+':00Z'
 const planned=await fetch(`http://localhost:${port}/api/calendar`,{method:'POST',headers:{Authorization:'Bearer '+people[0].secret,'Content-Type':'application/json'},body:JSON.stringify({do:'plan',title:'Plans with a guest',start:soon(5),end:soon(35),online:true,people:[{address:'mina@example.com',name:'Mina'}]})})
 if(!planned.ok)throw new Error(await planned.text())
 const {id}=await planned.json();let link
 for(let i=0;!link;i++){
  if(i>60)throw new Error('no invitation')
  await new Promise(r=>setTimeout(r,1000))
  for(const f of await readdir(join(work,'mail')))link??=(await readFile(join(work,'mail',f),'utf8')).replace(/=\r?\n/g,'').match(/http:\S+?\/portal\/call\/\d+-\d+-[0-9a-f]{40}/)?.[0]
 }
 step='guest waits';const outside=await browser.newContext({viewport:{width:390,height:780},permissions:['microphone','camera']}),guest=await outside.newPage()
 guest.on('pageerror',e=>errors.push('Mina: '+e.message));guest.setDefaultTimeout(30000)
 await outside.addInitScript(()=>{const Line=RTCPeerConnection;window.lines=[];window.RTCPeerConnection=class extends Line{constructor(o){super({...o,iceTransportPolicy:'relay'});lines.push(this)}}})
 await guest.goto(link);await on(guest,'.pc-self [data-call-do=mic]');await guest.click('.pc-self [data-call-do=camera]');await on(guest,'.pc-self [data-call-do=camera]')
 await guest.click('[data-call-do=join]');await guest.waitForSelector('[data-call][data-state=waiting]')
 step='guest rings';await alex.waitForSelector('.callcards a:has-text("Let in")')
 step='guest joins';await call.goto(site+'/call?about=meetings/'+id);await call.waitForSelector('[data-call][data-state=ready]');await call.click('[data-call-do=join]')
 await guest.waitForSelector('[data-call][data-state=in]');await sees(call,'Mina');await hears(call,'Mina')
 step='guest leaves';call.on('dialog',d=>d.accept());await call.hover('.calltiles figure[data-guest]');await call.click('.calltiles figure[data-guest] [data-call-do=out]')
 await guest.waitForSelector('[data-call][data-state=over]');await call.waitForSelector('.calltiles figure[data-guest]',{state:'detached'})
 if(errors.length)throw new Error(errors.join('\n'))
 console.log('Calls work: ringing, sound, pictures, a screen, leaving, a restart and a guest on a network that allows only websites')
}catch(e){
 console.error('Failed at '+step+': '+e.message+'\n'+errors.join('\n'))
 for(const c of browser.contexts())for(const p of c.pages())console.error(p.url(),await p.evaluate(()=>document.querySelector('[data-call]')?.innerText?.slice(0,400)+' '+document.querySelector('[data-call]')?.dataset.state).catch(()=>''),await p.evaluate(async()=>{const o=[];for(const l of window.lines||[])for(const x of (await l.getStats()).values())if((x.kind==='audio'&&(x.type==='media-source'||/^(in|out)bound-rtp$/.test(x.type)&&(x.packetsReceived||x.packetsSent)))||x.type==='media-playout')o.push([x.type,x.audioLevel,x.totalAudioEnergy,x.packetsSent||x.packetsReceived,x.totalSamplesDuration]);return JSON.stringify(o)}).catch(e=>e.message))
 process.exitCode=1
}finally{
 await browser.close();server?.kill();await rm(work,{recursive:true,force:true})
}
