// What a person does to fill in a form: click a field, type, choose from a list.
// Nothing here sets a value from inside the page.

const quote=x=>JSON.stringify(String(x))
// The field of a form by its name. In a table with lines a name such as
// order_lines[0][sol_quantity] is unique as well.
export const field=(form,name)=>form.locator(`[name=${quote(name)}]`)

// Choose from a list with a search field: by a part of the text, or the first.
async function pick(page,input,text){
 await input.click()
 const list=page.locator('#'+await input.getAttribute('aria-controls'))
 const options=list.locator('[role=option]:not([data-add]):not([data-quiet])')
 // While it searches, what is on the list is about to change its place.
 const found=()=>list.and(page.locator(':not([aria-busy])')).waitFor()
 if(text){
  // Safari can put the cursor back in the text just after the click.
  await found();await input.press('ControlOrMeta+a');await input.pressSequentially(text)
  await found();await options.filter({hasText:text}).first().click()
 }
 else{
  await list.locator('[role=option],[role=status]').first().waitFor()
  if(!await options.count()){await input.press('Escape');return false}
  await options.first().click()
 }
 return true
}

// Fill in one field. Without a value it gets a plain one that fits its kind.
export async function put(page,el,value){
 const x=await el.evaluate(el=>({tag:el.localName,type:el.type,held:el.classList.contains('bk-held'),min:el.min,max:el.max,step:el.step,long:el.maxLength,name:el.name,list:el.localName==='select'?[...el.options].map(o=>[o.value,o.text,o.disabled]):[]}))
 if(x.held){
  const input=el.locator('xpath=ancestor-or-self::*[preceding-sibling::*[contains(@class,"bk-combo")] or child::*[contains(@class,"bk-combo")]][1]').locator('xpath=(preceding-sibling::*|child::*)[contains(@class,"bk-combo")]').last().locator('input[role=combobox]')
  return pick(page,input,value)
 }
 if(x.tag==='select'){
  const to=value===undefined?x.list.find(o=>o[0]&&!o[2]):x.list.find(o=>o[0]===String(value)||o[1]===value)||x.list.find(o=>o[1].includes(value))
  if(!to){if(value===undefined)return false;throw new Error(`${x.name} does not offer ${value}, but ${x.list.map(o=>o[1])}`)}
  await el.selectOption(to[0]);return true
 }
 if(x.type==='checkbox'||x.type==='radio'){await el.setChecked(value??true);return true}
 if(x.type==='file'){await el.setInputFiles(value||{name:'note.txt',mimeType:'text/plain',buffer:Buffer.from('A note')});return true}
 const today=new Date().toISOString()
 const plain={reference:'T'+Date.now().toString(36),date:today.slice(0,10),'datetime-local':today.slice(0,16),month:today.slice(0,7),time:'09:00',email:'test@example.com',url:'https://example.com/',tel:'+1 555 0100',color:'#336699',
  number:String(Math.max(Number(x.min)||0,x.max?Math.min(1,Number(x.max)):1))}[/_reference$/.test(x.name)?'reference':x.type]??'Test '+Math.random().toString(36).slice(2,8)
 await el.fill(String(value??(x.long>0?plain.slice(0,x.long):plain)));return true
}

// While somebody types, the page asks the server what follows from it. Wait for
// the answer, as a person who reads the total does.
const asking=new WeakMap
function watch(page){
 if(asking.has(page))return
 const open=new Set;asking.set(page,open)
 page.on('request',r=>{if(/\/calculate$|\/preview$/.test(r.url()))open.add(r)})
 for(const end of ['requestfinished','requestfailed'])page.on(end,r=>open.delete(r))
}
async function settle(page,form){
 if(!await form.evaluate(f=>'calculate' in f.dataset||'preview' in f.dataset))return
 for(let n=0;n<25;n++){await page.waitForTimeout(200);if(!asking.get(page).size)return}
}

// Fill in what the form cannot do without, and what values names, from the top
// to the bottom. The first line of a table counts as needed, with its first
// choice. A value of undefined takes the first choice, or any plain value.
export async function fill(page,form,values={}){
 const done=new Set
 watch(page)
 // A choice can bring other fields, or empty them, so look again.
 for(let round=0;round<3;round++){
  const names=await form.evaluate((form,given)=>{
   const first=new Set
   for(const table of form.querySelectorAll('table[data-lines]')){
    const x=table.querySelector('[data-line]')?.querySelector('select[name],input[name]:not([type=hidden])')
    if(x&&!x.value)first.add(x.name)
   }
   const list=[...form.elements].filter(x=>x.name&&!x.disabled&&(given.includes(x.name)||first.has(x.name)||(x.required||x.getAttribute('aria-required')==='true')&&!x.value&&x.type!=='hidden'))
   return [...new Set(list.map(x=>x.name))]
  },Object.keys(values).filter(x=>!done.has(x)))
  if(!names.length)break
  for(const name of names){const el=field(form,name).last();await show(el);await put(page,el,values[name]);done.add(name)}
  await settle(page,form)
 }
 const missing=Object.keys(values).filter(x=>!done.has(x))
 if(missing.length)throw new Error('there is no field '+missing)
}
// A field can be under More fields, which somebody opens first.
async function show(el){
 const fold=el.locator('xpath=ancestor::details[not(@open)]')
 for(let n=await fold.count();n>0;n--)await fold.first().locator('summary').first().click()
}

// Come to a form as a person does: by the button that opens it, which can be in
// a menu itself. Says whether there is such a way. The page can bring a new
// copy of a button at any moment, so a click that finds nothing starts again.
export async function open(page,el){
 for(let n=0;n<8;n++){
  if(await el.isVisible())return true
  // The outermost closed thing around it, and the button for that.
  const by=(await el.evaluateHandle(function find(el,deep){
   let shut=null
   for(let x=el;x;x=x.parentElement){
    if(x.matches('details:not([open])')&&!x.querySelector(':scope>summary').contains(el))shut=x
    else if(x.matches('[popover]:not(:popover-open),dialog:not([open])'))shut=x
   }
   if(!shut)return null
   // A field called id hides that of the form.
   const id=shut.getAttribute('id')
   const all=shut.localName==='details'?[shut.querySelector(':scope>summary')]:[...document.querySelectorAll(`[popovertarget="${id}"]:not([popovertargetaction=hide]),[data-show-dialog="${id}"]`)]
   for(const by of all)if(by.checkVisibility())return by
   for(const by of all){const way=(deep||0)<4&&find(by,(deep||0)+1);if(way)return way}
   return null
  })).asElement()
  if(!by)return false
  await by.click({timeout:2000}).catch(()=>{});await page.waitForTimeout(50)
 }
 return el.isVisible()
}

// Press the button of a form. Gives what the server answered and what the
// person reads when it refuses. A form that sends nothing is a fault.
export async function send(page,form,button='button:not([type=button]):not([type=reset])'){
 const to=new URL(await form.getAttribute('action'),page.url()).pathname
 const answer=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname===to,{timeout:10000}).catch(()=>null)
 // The browser itself stops at a field that is not right.
 const wrong=await form.evaluate(f=>[...f.elements].filter(x=>x.willValidate&&!x.checkValidity()).map(x=>x.name+': '+x.validationMessage).join(', '))
 if(wrong)throw new Error('the browser does not accept '+wrong)
 await form.locator(button).filter({visible:true}).first().click()
 const response=await answer
 if(!response)throw new Error('the button sends nothing')
 const status=response.status();let said=''
 if(status>=300){
  const seen=page.locator('[data-error],[data-problem],[role=alert],.notice,.toast').filter({visible:true}).filter({hasText:/\S/})
  await seen.first().waitFor({timeout:5000}).catch(()=>{})
  said=(await seen.allInnerTexts()).join(' ').replace(/\s+/g,' ').trim()
 }else await page.waitForTimeout(150)
 return {status,said}
}

// Change something in a form that is there already, as its button only shows then.
export async function touch(page,form){
 for(const el of await form.locator('input[type=text],input:not([type]),textarea').all()){
  if(!await el.isVisible()||!await el.isEditable()||await el.getAttribute('role')==='combobox')continue
  await el.fill((await el.inputValue()||'Test')+'1');return true
 }
 return false
}
