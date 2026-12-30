// Somebody of support asks to look into a workspace, an administrator says
// yes, and stops it again while pages are open. TestSupportInBrowser starts the
// server and runs this. SHOTS names a directory for pictures of each page.
import {createRequire} from 'node:module'
import {join} from 'node:path'

const {chromium,webkit}=createRequire(process.env.PLAYWRIGHT||import.meta.url)('playwright-core')
const [port]=process.argv.slice(2),desk=`http://localhost:${port}`,north=`http://127.0.0.1:${port}/app`
const browser=process.env.WEBKIT?await webkit.launch({executablePath:process.env.WEBKIT}):await chromium.launch({...process.env.CHROME?{executablePath:process.env.CHROME}:{channel:'chrome'},args:['--no-sandbox']})
// The password goes to the own site of each person only.
const person=async(login,secret,origin)=>{
 const context=await browser.newContext({viewport:{width:1360,height:900}})
 await context.route(url=>url.origin===origin,route=>route.continue({headers:{...route.request().headers(),authorization:'Basic '+Buffer.from(login+':'+secret).toString('base64')}}))
 return context.newPage()
}
const check=(ok,text)=>{if(!ok)throw new Error(text)}
const shot=async(page,name)=>{if(process.env.SHOTS)await page.screenshot({path:join(process.env.SHOTS,name+'.png')})}
try{
 const helen=await person('helen','helen'.repeat(5),desk),alex=await person('alex','alex',new URL(north).origin)
 const first=await helen.goto(desk+'/visits?tenant=north');check(first.status()===200,`the desk answers ${first.status()}: ${await first.text()}`)
 await helen.locator('[name=ticket]').fill('case-7');await helen.locator('[name=reason]').fill('An order looks wrong');await helen.locator('[name=minutes]').fill('60')
 await helen.locator('form:has([value=ask]) button').click();await helen.getByText('Withdraw').waitFor();await shot(helen,'1-desk')

 // The administrator reads it and says yes for less time.
 await alex.goto(north+'/support_access');await shot(alex,'2-asked')
 const answer=alex.locator('[data-part=support-request] form')
 await answer.locator('[name=role]').selectOption('sales');await answer.locator('[name=minutes]').fill('30');await answer.locator('[value=approve]').click()
 await alex.getByText('Looking now').first().waitFor();await shot(alex,'3-open')

 await helen.goto(desk+'/visits?tenant=north');await helen.getByRole('button',{name:'Open'}).click()
 await helen.getByRole('button',{name:'Enter the workspace now'}).click()
 await helen.waitForURL(url=>url.href.startsWith(north));await helen.locator('#support-bar,.support-bar').first().waitFor();await shot(helen,'4-home')
 await helen.goto(north+'/orders');await shot(helen,'5-orders')
 await helen.locator('main a[href*="orders/"],main a[href*="selected=orders"]').first().click();await helen.waitForLoadState();await shot(helen,'6-order')
 const second=await helen.context().newPage();await second.goto(north+'/contacts');await shot(second,'7-contacts')
 check((await second.content()).includes('[masked]')||(await second.content()).includes('Contact #'),'the contacts are not masked')

 // Both pages stay open while the administrator looks what they viewed, and stops it.
 await alex.goto(north+'/support_access?visit=1');await alex.locator('table.register').waitFor();await shot(alex,'8-seen')
 await alex.goto(north+'/support_access');await alex.locator('[value=stop]').click()
 for(const page of[helen,second]){
  await page.waitForURL(/\/support\/ended/,{timeout:9000})
  check(!(await page.content()).includes('Contact #'),'an ended page still shows something')
 }
 await shot(helen,'9-ended')
 await helen.goBack().catch(()=>{});await helen.waitForTimeout(500)
 check(!(await helen.locator('body').innerText().catch(()=>'')).includes('SOR-'),'going back shows the page again')
 await helen.goto(north+'/orders').catch(()=>{});check(!(await helen.content()).includes('support-bar'),'the workspace opens again')
 console.log('support looked, and was stopped')
}finally{await browser.close()}
