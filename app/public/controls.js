// Local-only shell preferences. No CRM data or templates live here.
(()=>{
 const app=document.querySelector('#app'),sidebar=app?.querySelector('workspace-nav')
 if(!sidebar)return
 const toggle=app.querySelector('[data-sidebar]'),mobile=matchMedia('(max-width:899px)')
 // Another company has favorites of its own.
 const base=document.querySelector('script[data-base]')?.dataset.base||'/app',own=base==='/app'?'':base+':'
 function read(k){try{return JSON.parse(localStorage.getItem('bk:'+own+k))}catch{return null}}
 function store(k,value){try{localStorage.setItem('bk:'+own+k,JSON.stringify(value))}catch{}}
 function menu(open){
  app.classList.toggle('mobile',mobile.matches&&open)
  app.classList.toggle('collapsed',!mobile.matches&&!open)
  toggle.setAttribute('aria-expanded',String(open))
  if(!mobile.matches)store('collapsed',!open)
 }
 function reset(){menu(!mobile.matches&&!read('collapsed'))}
 toggle.onclick=()=>menu(toggle.getAttribute('aria-expanded')!=='true')
 mobile.onchange=reset;reset()
 document.addEventListener('click',e=>{
  if(!app.classList.contains('mobile')||toggle.contains(e.target)||sidebar.contains(e.target)||e.target.closest('.bk-commands'))return
  menu(false);e.preventDefault();e.stopPropagation()
 },true)
 document.addEventListener('keydown',e=>{
  if(e.key==='Escape')menuIfMobile()

 })
 // A long menu shows the group of this page, and those that somebody opened.
 function groups(){
  const heads=[...sidebar.querySelectorAll('.menurows>h5')].map(head=>{
   const links=[];for(let x=head.nextElementSibling;x&&x.matches('a');x=x.nextElementSibling)links.push(x)
   return {head,links}
  }).filter(g=>g.links.length)
  if(heads.reduce((n,g)=>n+g.links.length,0)<30)return
  const kept=read('groups')||{}
  for(const {head,links} of heads){
   const name=head.textContent,here=links.some(a=>a.matches('.current,[aria-current=page]')||new URL(a.href).pathname===location.pathname)
   const button=document.createElement('button');button.type='button';button.textContent=name
   const badge=document.createElement('b');badge.title=say('Something waits here');button.append(badge)
   head.replaceChildren(button);head.className='group'
   const show=open=>{
    button.setAttribute('aria-expanded',String(open))
    for(const a of links)a.hidden=!open
    badge.hidden=open||!links.some(a=>a.querySelector('b')?.textContent.trim())
   }
   button.onclick=()=>{const open=button.getAttribute('aria-expanded')!=='true';kept[name]=open;store('groups',kept);show(open)}
   show(here||(kept[name]??false))
   document.addEventListener('bk-refresh',()=>show(button.getAttribute('aria-expanded')==='true'))
  }
 }
 function menuIfMobile(){if(app.classList.contains('mobile'))menu(false)}
 document.addEventListener('bk-search',menuIfMobile)
 function bookmarks(){
  for(const target of sidebar.querySelectorAll('[data-saved]')){
   const key=target.dataset.saved,items=read(key)||[]
   target.replaceChildren()
   items.forEach(({title,path},i)=>{
    if(!/^\/[a-z]/.test(path))return
    const line=document.querySelector('#saved-link').content.cloneNode(true)
    const link=line.querySelector('a');link.textContent=title;link.href=path
    line.querySelector('button').onclick=()=>{items.splice(i,1);store(key,items);bookmarks()}
    target.append(line)
   })
  }
  const active=new URL(location.href),mount=document.querySelector('script[data-base]')?.dataset
  active.hash=''
  if(mount?.home&&(active.pathname===mount.base||active.pathname===mount.base+'/'))active.pathname=mount.base+mount.home
  const links=[...sidebar.querySelectorAll('a[href]')],exact=links.some(link=>link.href===active.href)
  for(const link of links){
   const to=new URL(link.href)
   link.classList.toggle('current',link.href===active.href||!to.search&&(!exact&&active.pathname===to.pathname||active.pathname.startsWith(to.pathname+'/')))
  }
 }
 bookmarks();groups()
 document.addEventListener('bk-refresh',bookmarks)
 // The order of the column boxes is the order of the columns.
 document.addEventListener('click',e=>{
  const row=e.target.closest('[data-raise]')?.parentElement
  if(row?.previousElementSibling){row.previousElementSibling.before(row);row.querySelector('[data-raise]').focus()}
  if(e.target.closest('[data-unpick]')){
   const boxes=e.target.closest('[data-collection]').querySelectorAll('[data-pick]')
   for(const box of boxes)box.checked=false
   boxes[0]?.dispatchEvent(new Event('change',{bubbles:true}))
  }
 })
 document.addEventListener('click',e=>{
  const pin=e.target.closest('[data-bookmark]'),key=pin?.dataset.bookmark
  if(!key)return
  const name=key==='pins'?pin.closest('.doc')?.querySelector('h1')?.textContent:prompt(say('Name this view'))
  if(!name)return
  const path=key==='pins'?new URL(pin.dataset.path||location.href,location.href).pathname:location.pathname+location.search
  const items=read(key)||[]
  store(key,items.some(x=>x.path===path)?items.filter(x=>x.path!==path):[...items,{title:name,path}])
  bookmarks()
 })
 // Goods can only come back for units that are credited, so that number follows.
 document.addEventListener('input',e=>{
  if(!e.target.matches('[data-leads]'))return
  const back=e.target.closest('tr').querySelector('[data-follows]')
  if(!back)return
  const all=back.value===back.max
  back.max=Math.min(e.target.value||0,back.dataset.cap??Infinity)
  if(all||Number(back.value)>Number(back.max))back.value=back.max
 })
 document.addEventListener('click',e=>{
  const form=e.target.closest('[data-zero]')?.form
  if(!form)return
  const counts=form.querySelectorAll('[data-leads]')
  for(const count of counts){count.value=0;count.dispatchEvent(new Event('input',{bubbles:true}))}
  counts[0]?.select()
 })
 // A long menu opens where the current page is.
 const here=[...sidebar.querySelectorAll('a[href]')].find(a=>!a.search&&(location.pathname===a.pathname||location.pathname.startsWith(a.pathname+'/')))
 if(here){
  const rows=here.closest('.menurows'),box=rows&&rows.scrollHeight>rows.clientHeight&&getComputedStyle(rows).overflowY!=='visible'?rows:sidebar
  const top=here.getBoundingClientRect().top-box.getBoundingClientRect().top+box.scrollTop
  if(top+here.offsetHeight>box.clientHeight)box.scrollTop=top-box.clientHeight*.6
 }
 // Entries chosen for one bank line have to add up to it.
 function adds(form){
  const boxes=[...form.querySelectorAll('[data-adds-amount]')],sum=boxes.reduce((n,b)=>n+(b.checked?Math.round(b.dataset.addsAmount*100):0),0)
  const out=form.querySelector('[data-adds-sum]'),go=form.querySelector('[data-adds-go]')
  if(!out)return
  out.textContent=(sum/100).toLocaleString(document.documentElement.lang||'en-US',{style:'currency',currency:form.dataset.unit||'USD'})
  go.disabled=sum!==Math.round(form.dataset.adds*100)||!boxes.some(b=>b.checked)
 }
 document.querySelector('tr.opened')?.scrollIntoView({block:'start'})
 function chosen(){document.querySelectorAll('form[data-adds]').forEach(adds)}
 chosen()
 document.addEventListener('bk-refresh',chosen)
 document.addEventListener('change',e=>{const form=e.target.closest?.('form[data-adds]');if(form)adds(form)})
 document.addEventListener('click',e=>{
  const action=e.target.closest('[data-pick-sure]')?.dataset.pickSure
  if(!action)return
  const boxes=[...document.querySelectorAll('[data-pick]')]
  for(const box of boxes)box.checked=box.dataset.runs.split(' ').includes(action)
  boxes[0]?.dispatchEvent(new Event('change',{bubbles:true}))
 })
 // One form puts off any item: the button that opens it says which one.
 document.addEventListener('click',e=>{
  const item=e.target.closest('[popovertarget=snooze][data-item]')?.dataset.item
  if(item)document.querySelector('#snooze [name=item]').value=item
  const go=e.target.closest('[data-pickday]')
  if(!go)return
  const day=go.form.querySelector('[data-until]')
  if(!day.value||!day.checkValidity()){e.preventDefault();day.required=true;day.reportValidity();return}
  go.name='until';go.value=day.value
 })
})()
// A company with books in another currency needs to know what that is worth.
document.addEventListener('change',e=>{
 const pick=e.target.closest?.('select[data-books]')
 if(!pick)return
 const form=pick.form,other=pick.value!==pick.dataset.books,rate=form.elements.rate
 form.querySelectorAll('[data-worth]:not(option)').forEach(x=>x.hidden=!other)
 form.querySelector('[data-code]').textContent=pick.value
 rate.required=other
 rate.value=other?pick.selectedOptions[0].dataset.worth||'':''
})
// A call that somebody does not want to join stays out of sight in this window.
function quietCalls(){
 const gone=JSON.parse(sessionStorage.getItem('calls-hidden')||'[]')
 for(const x of document.querySelectorAll('[data-call-card]'))x.hidden=gone.includes(x.dataset.callCard)
}
document.addEventListener('click',e=>{
 const card=e.target.closest?.('[data-call-hide]')?.closest('[data-call-card]')
 if(!card)return
 sessionStorage.setItem('calls-hidden',JSON.stringify([...JSON.parse(sessionStorage.getItem('calls-hidden')||'[]'),card.dataset.callCard].slice(-20)))
 quietCalls()
})
document.addEventListener('bk-refresh',quietCalls)
document.addEventListener('DOMContentLoaded',quietCalls)
