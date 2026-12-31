// The page with add-ons. A chosen file goes into the text of the form, so that
// pasting its text works as well.
document.addEventListener('change',async e=>{
 const from=e.target.closest?.('[data-addon-file]');if(!from||!from.files[0])return
 const text=from.form.elements.file;text.value=await from.files[0].text();from.value='';text.focus()
})
