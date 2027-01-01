// The page with add-ons. A chosen file goes into the text of the form, so that
// pasting its text works as well.
document.addEventListener('change',async e=>{
 const from=e.target.closest?.('[data-addon-file]');if(!from||!from.files[0])return
 const text=from.form.elements.file;text.value=await from.files[0].text();from.value='';text.focus()
})
// A file that cannot be made says why below the form, and what was filled in
// stays. Without this script the browser asks for the file itself.
document.addEventListener('submit',async e=>{
 const form=e.target.closest?.('[data-addon-make]');if(!form)return
 e.preventDefault()
 const said=form.querySelector('[data-error]')||form.insertBefore(Object.assign(document.createElement('p'),{}),form.querySelector('.boxfoot'))
 said.dataset.error='';said.setAttribute('role','alert');said.textContent=''
 const answer=await fetch(form.action+'?'+new URLSearchParams(new FormData(form)),{headers:{Accept:'application/json'}}).catch(()=>null)
 if(!answer){form.submit();return}
 if(!answer.ok){said.textContent=(await answer.text()).trim();return}
 const link=document.createElement('a')
 link.href=URL.createObjectURL(await answer.blob())
 link.download=answer.headers.get('Content-Disposition')?.match(/filename="([^"]+)"/)?.[1]||'add-on.json'
 link.click();setTimeout(()=>URL.revokeObjectURL(link.href),60000)
})
