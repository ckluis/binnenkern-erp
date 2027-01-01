// Two browsers with a test microphone, camera and screen call each other. They
// have to hear and see each other, also after the server was started again. A
// guest joins from the link in the invitation, through the way for networks that
// allow only websites. This needs openssl for a certificate.
//
//   go build -o /tmp/binnenkern github.com/ckluis/binnenkern/cmd/binnenkern
//   npm install --no-save playwright-core
//   node tests/calls.mjs /tmp/binnenkern
//
// CHROME names another browser than the installed Chrome, and SHOTS a directory
// for pictures of the recording.
import {chromium} from 'playwright-core'
import {execFileSync,spawn} from 'node:child_process'
import {once} from 'node:events'
import {cp,mkdir,mkdtemp,readdir,readFile,rm,writeFile} from 'node:fs/promises'
import {rmSync} from 'node:fs'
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
 server=spawn(process.argv[2],['-app',join(work,'app'),'-port',String(port)],{env:{...process.env,BINNENKERN_RATES_ADDRESS:'http://127.0.0.1:1/',BINNENKERN_CALLS:'8392',BINNENKERN_CALLS_RELAY:'localhost:8393',BINNENKERN_CALLS_RELAY_CERTIFICATE:join(work,'cert.pem'),BINNENKERN_CALLS_RELAY_KEY:join(work,'key.pem'),BINNENKERN_ADDRESS:`http://localhost:${port}`,BINNENKERN_MAIL:join(work,'mail.json'),BINNENKERN_IDENTITIES:join(work,'people.json')},stdio:['ignore','inherit','inherit']})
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
 // A browser opens six lines to one place, and every page keeps some open. So
 // each of many has a browser of their own.
 const another=async()=>{const c=await browser.newContext({viewport:{width:900,height:600},permissions:['microphone','camera'],extraHTTPHeaders:{Authorization:'Bearer '+people[2].secret}});await c.addInitScript(()=>{try{localStorage.setItem('bk-call','{"mic":false}')}catch{/* An empty page has none. */}});return c.newPage()}
 const shot=(page,name)=>process.env.SHOTS&&page.screenshot({path:join(process.env.SHOTS,name+'.png')})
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
 // It goes on when somebody else changes something.
 await sam.click('footer [data-call-do=mic]');await mayas.waitForSelector('.calltiles figure[data-silent]:has-text("Sam")');await sam.click('footer [data-call-do=mic]');await mayas.waitForSelector('.calltiles figure:not([data-silent]):has-text("Sam")')
 await on(mayas,'footer [data-call-do=screen]');const at=()=>document.querySelector('.calltiles figure[data-kind=screen] video').currentTime,shown=await sam.evaluate(at);await sam.waitForFunction(x=>document.querySelector('.calltiles figure[data-kind=screen] video')?.currentTime>x+.3,shown)
 if(!await call.isDisabled('footer [data-call-do=screen]'))throw new Error('two people can show a screen')
 await mayas.click('footer [data-call-do=screen]');await call.waitForSelector('.calltiles figure[data-kind=screen]',{state:'detached'})

 step='refuse a recording';await call.click('footer [popovertarget=call-record]');await call.click('[data-call-do=record]')
 await mayas.click('[data-call-do=allow]');await call.waitForSelector('[data-tape=waits]');await sam.click('[data-call-do=refuse]')
 await call.waitForSelector('[data-tape=""]');await mayas.waitForSelector('[data-tape=""]')

 step='leave';await sam.click('footer [data-call-do=leave]');await sam.waitForSelector('[data-call][data-state=left]')
 await call.waitForSelector('.calltiles figure:has-text("Sam")',{state:'detached'})

 // Everybody is heard with sixteen, and with more those who spoke last. The
 // others come without a microphone, and the sound of Maya goes on.
 step='grow past sixteen';await sam.click('[data-call-do=again]');await on(sam,'.callself [data-call-do=mic]');await sam.click('.callself [data-call-do=mic]');await sam.waitForSelector('.callself [data-call-do=mic][aria-pressed=false]')
 const crowd=[sam]
 const count=(page,n)=>page.waitForFunction(n=>[...document.querySelectorAll('[data-call-count]')].some(x=>x.textContent===String(n)),n)
 const line=()=>call.evaluate(async()=>{let n=0;for(const x of (await lines.at(-1).getStats()).values())if(x.type==='inbound-rtp'&&x.kind==='audio')n=Math.max(n,x.packetsReceived);return[lines.length,n]})
 await sam.click('[data-call-do=join]');await count(call,3)
 for(let i=4;i<=18;i++){
  const page=await another();page.setDefaultTimeout(30000);page.on('pageerror',e=>errors.push('one of many: '+e.message));crowd.push(page)
  await page.goto(site+'/call?about=channels/1');await page.waitForSelector('[data-call][data-state=ready]');await page.click('[data-call-do=join]');await page.waitForSelector('[data-call][data-state=in]');await count(call,i)
  if(i===16){if(await call.locator('.calltiles figure').count()!==16)throw new Error('not everybody has a tile in a call of sixteen');await hears(call,'Maya')}
 }
 const [before]=await line();await call.waitForSelector('[data-call-crowd]:visible');await hears(call,'Maya');await sees(call,'Maya');await hears(mayas,'Alex')
 const tiles=await call.locator('.calltiles figure').count();if(tiles<2||tiles>15)throw new Error('a large call has '+tiles+' tiles')
 step='speak in a large call';const last=crowd.at(-1),seat=await last.evaluate(()=>call.seat)
 if(await call.locator(`.calltiles figure[data-seat="${seat}"]`).count())throw new Error('whoever came last has a tile before they speak')
 await last.click('footer [data-call-do=mic]');await call.waitForSelector(`.calltiles figure[data-seat="${seat}"][data-speaking]`);await mayas.waitForSelector(`.calltiles figure[data-seat="${seat}"][data-speaking]`)
 await hears(call,'Maya');if((await line())[0]!==before)throw new Error('the connection began anew')
 step='list everybody';await call.click('footer [popovertarget=call-people]');if(await call.locator('#call-people li:visible').count()!==18)throw new Error('the list lacks somebody')
 await shot(call,'people');await call.fill('[data-call-find]','may');if(await call.locator('#call-people li:visible').count()!==1)throw new Error('the search finds too much');await call.fill('[data-call-find]','');await call.keyboard.press('Escape');await shot(call,'crowd')
 step='shrink';for(const page of crowd.slice(1))await page.context().close();await sam.click('footer [data-call-do=leave]');await count(call,2);await hears(call,'Maya')
 await call.waitForSelector('[data-call-crowd]',{state:'hidden'})

 step='restart';await stop();await call.waitForSelector('[data-call][data-state=back]');await start()
 await call.waitForSelector('[data-call][data-state=in]');await mayas.waitForSelector('[data-call][data-state=in]')
 await sees(call,'Maya');await sees(mayas,'Alex');await hears(call,'Maya')

 step='end';await call.click('footer [data-call-do=leave]');await mayas.click('footer [data-call-do=leave]')
 await maya.waitForSelector('.callcards section',{state:'detached'})
 step='invite';const soon=n=>new Date(Date.now()+n*60e3).toISOString().slice(0,16)+':00Z'
 const planned=await fetch(`http://localhost:${port}/api/calendar`,{method:'POST',headers:{Authorization:'Bearer '+people[0].secret,'Content-Type':'application/json'},body:JSON.stringify({do:'plan',title:'Plans with a guest',start:soon(5),end:soon(35),online:true,people:[{user:2},{address:'mina@example.com',name:'Mina'}]})})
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
 step='record';await call.click('footer [popovertarget=call-record]');await shot(call,'choose');await call.click('[data-call-do=record]')
 await guest.waitForSelector('[data-tape=asks]');await call.waitForSelector('[data-tape=waits]')
 await shot(guest,'asked');await guest.click('[data-call-do=allow]');await guest.waitForSelector('[data-tape=on]');await call.waitForSelector('[data-tape=on]')
 step='come later';await mayas.goto(site+'/call?about=meetings/'+id);await mayas.waitForSelector('[data-call][data-state=ready]');await mayas.click('[data-call-do=join]')
 await mayas.waitForSelector('[data-tape=ahead]');if(await call.locator('.calltiles figure:has-text("Maya")').count())throw new Error('Maya came in without knowing');await shot(mayas,'ahead')
 await mayas.click('[data-call-do=join]');await sees(call,'Maya');await mayas.waitForSelector('[data-tape=on]');await shot(call,'on');await shot(guest,'guest')
 await call.waitForTimeout(9000)
 step='stop recording';await guest.click('[data-call-do=stop]');await call.waitForSelector('[data-tape=""]')
 step='play';for(let i=0;;i++){await alex.goto(site+'/recordings');if(await alex.locator('.recordingpage a.related').count())break;if(i>30)throw new Error('there is no recording');await alex.waitForTimeout(500)}
 await alex.click('.recordingpage a.related');await alex.waitForSelector('video.recordingplay')
 const tape=await alex.evaluate(async()=>{
  const v=document.querySelector('video.recordingplay');if(v.readyState<1)await new Promise((y,n)=>{v.onloadedmetadata=y;v.onerror=()=>n(new Error(v.error.message))})
  const jumped=new Promise(y=>v.onseeked=y);v.currentTime=5;await jumped
  const raw=await(await fetch(v.src)).arrayBuffer(),sound=await new OfflineAudioContext(1,48000,48000).decodeAudioData(raw)
  return{long:v.duration,at:v.currentTime,wide:v.videoWidth,sound:sound.duration,loud:Math.max(...sound.getChannelData(0).filter((x,i)=>i%7===0).slice(0,60000))}
 })
 console.log('A recording of',tape);if(!(tape.long>7&&tape.long<60&&tape.at>4&&tape.wide===1280&&tape.sound>7))throw new Error('the recording is not right: '+JSON.stringify(tape))
 if(!process.env.SILENT&&!(tape.loud>.001))throw new Error('nothing is heard in the recording')
 await shot(alex,'play');await maya.goto(site+'/recordings');if(!await maya.locator('.recordingpage a.related').count())throw new Error('Maya cannot open the recording');await shot(maya,'list')
 await sam.goto(alex.url());if(await sam.locator('video').count())throw new Error('Sam opens a recording of others')
 step='delete a recording';await alex.click('[popovertarget=recording-delete]');await alex.click('[data-delete-recording]');await alex.waitForSelector('.recordingpage .empty')
 step='guest leaves';call.on('dialog',d=>d.accept());await call.hover('.calltiles figure[data-guest]');await call.click('.calltiles figure[data-guest] [data-call-do=out]')
 await guest.waitForSelector('[data-call][data-state=over]');await call.waitForSelector('.calltiles figure[data-guest]',{state:'detached'})
 if(errors.length)throw new Error(errors.join('\n'))
 console.log('Calls work: ringing, sound, pictures, a screen, leaving, a restart, a recording and a guest on a network that allows only websites')
}catch(e){
 console.error('Failed at '+step+': '+e.message+'\n'+errors.join('\n'))
 // A page that hangs does not answer.
 setTimeout(()=>{server?.kill();rmSync(work,{recursive:true,force:true});process.exit(1)},60000).unref()
 for(const c of browser.contexts())for(const p of c.pages())console.error(p.url(),await p.evaluate(()=>document.querySelector('[data-call]')?.innerText?.slice(0,400)+' '+document.querySelector('[data-call]')?.dataset.state).catch(()=>''),await p.evaluate(async()=>{const o=[];for(const l of window.lines||[])for(const x of (await l.getStats()).values())if((x.kind==='audio'&&(x.type==='media-source'||/^(in|out)bound-rtp$/.test(x.type)&&(x.packetsReceived||x.packetsSent)))||x.type==='media-playout')o.push([x.type,x.audioLevel,x.totalAudioEnergy,x.packetsSent||x.packetsReceived,x.totalSamplesDuration]);return JSON.stringify(o)}).catch(e=>e.message))
 process.exitCode=1
}finally{
 await browser.close();server?.kill();await rm(work,{recursive:true,force:true})
}
