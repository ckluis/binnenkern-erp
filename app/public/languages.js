// The page with languages. A text is saved when somebody leaves its field.
(()=>{
 const base=document.querySelector('script[data-base]')?.dataset.base||'/app'
 async function send(path,body){
  const form=body instanceof FormData
  const r=await fetch(path,{method:'POST',headers:form?{Accept:'application/json'}:{Accept:'application/json','Content-Type':'application/json'},body:form?body:JSON.stringify(body)})
  if(!r.ok)throw Error((await r.text()).trim()||say('This did not work. Try again.'))
  return r.json()
 }
 const add=document.querySelector('[data-texts-add]')
 if(add)add.onsubmit=async e=>{
  e.preventDefault()
  try{const x=await send('/api/translations',{op:'add',locale:add.locale.value});location.href=base+'/languages?in='+x.language+'&show=missing'}
  catch(e){add.querySelector('.langsaid').textContent=e.message}
 }
 const page=document.querySelector('[data-texts]')
 if(!page)return
 const language=page.dataset.texts,said=page.querySelector('[data-texts-said]')
 const fields=[...page.querySelectorAll('.langtexts textarea')]
 function grow(t){t.style.height='auto';t.style.height=t.scrollHeight+2+'px'}
 async function save(t){
  const words=t.value.trim(),li=t.closest('li'),note=li.querySelector('.langnote')
  if(words===t.dataset.kept)return
  note.className='langnote';note.textContent=say('Saving')
  try{
   await send('/api/translations',{op:'save',language,text:li.dataset.text,words})
   // Without words of its own a text has those that came with the app.
   if(!words)t.value=t.dataset.came
   t.dataset.kept=t.value.trim();note.textContent=say('Saved');li.classList.toggle('done',!!t.dataset.kept)
   const back=li.querySelector('[data-texts-back]');if(back)back.hidden=t.dataset.kept===t.dataset.came
   t.removeAttribute('aria-invalid');grow(t)
  }catch(e){note.classList.add('bad');note.textContent=e.message;t.setAttribute('aria-invalid','true')}
 }
 for(const t of fields){
  grow(t);t.oninput=()=>grow(t);t.onchange=()=>save(t)
  // Enter goes on with the next text. With Shift it starts a new line.
  t.onkeydown=e=>{
   if(e.key!=='Enter'||e.shiftKey||e.isComposing)return
   e.preventDefault();const next=fields[fields.indexOf(t)+1]
   if(next)next.focus();else t.blur()
  }
 }
 page.addEventListener('click',async e=>{
  const back=e.target.closest('[data-texts-back]'),turn=e.target.closest('[data-texts-turn]')
  if(back){const t=back.closest('li').querySelector('textarea');t.value='';save(t)}
  if(turn)try{await send('/api/translations',{op:turn.dataset.textsTurn,language});location.reload()}catch(e){said.textContent=e.message}
 })
 page.querySelector('[data-texts-file]').onchange=async e=>{
  const file=e.target.files[0];if(!file)return
  page.querySelector('#texts-file').hidePopover();said.className='langsaid';said.textContent=say('Reading the file')
  const form=new FormData();form.append('language',language);form.append('file',file);e.target.value=''
  try{
   const x=await send('/api/translations/file',form),parts=[x.saved===1?say('1 text saved.'):say('{1} texts saved.',x.saved)]
   if(x.same)parts.push(say('{1} were the same already.',x.same))
   if(x.gone)parts.push(say('{1} are not in the app.',x.gone))
   if(x.refused)parts.push(say('{1} were left out:',x.refused))
   const p=document.createElement('p');p.textContent=parts.join(' ')+' '
   if(x.saved){const a=document.createElement('a');a.href=location.href;a.textContent=say('Show them');if(!x.refused)p.append(a)}
   said.replaceChildren(p)
   if(x.wrong.length){
    const ul=document.createElement('ul')
    for(const w of x.wrong){const li=document.createElement('li');li.textContent=(w.line?say('Line {1}',w.line)+' · ':'')+w.text+' · '+w.reason;ul.append(li)}
    said.append(ul)
   }
  }catch(e){said.className='langsaid bad';said.textContent=e.message}
 }
})()
