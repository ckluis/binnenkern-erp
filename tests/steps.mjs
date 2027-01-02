// The main step of each module, by clicking and typing, with what comes of it.
// Each one starts with its own records, so that they can run beside each other.
import {field,fill,open,put,send} from './filling.mjs'
import {day,monday,word} from './values.mjs'

export const steps=(site,headers,colleague)=>{
 const one='Mounting bracket',customer='Northwind',code=()=>word().toUpperCase()
 const read=async path=>(await fetch(site+path.replace('/app/','/api/'),{headers:{...headers,Accept:'application/json'}})).json()
 // What a record says in the end. The answer of the server can still be on its way.
 async function says(path,want){
  let now
  for(let i=0;i<30;i++){
   now=await read(path)
   if(Object.entries(want).every(([k,v])=>String(now[k])===String(v)))return now
   await new Promise(r=>setTimeout(r,200))
  }
  throw new Error(`${path} has ${JSON.stringify(Object.fromEntries(Object.keys(want).map(k=>[k,now[k]])))} and not ${JSON.stringify(want)}`)
 }
 const saved=({status,said})=>{if(status>=300)throw new Error('refused: '+said)}
 // A new record, from the page for it. Gives its address.
 async function make(page,route,values){
  await page.goto(`${site}/app/create?resource=${route}`)
  const form=page.locator(`form[data-create=yes][action$="/actions/${route}"]`).first(),at=page.url()
  await fill(page,form,values);saved(await send(page,form))
  await page.waitForURL(url=>url.href!==at)
  return new URL(page.url()).pathname
 }
 // An action on the page of a record.
 async function press(page,path,name,values={}){
  if(path)await page.goto(site+path)
  const form=page.locator(`form[action$="/api/actions/${name}"]`).first()
  await form.waitFor({state:'attached'})
  if(!await open(page,form))throw new Error(`there is no button for ${name}`)
  await fill(page,form,values);saved(await send(page,form))
 }
 // The record that came out of it, by the link on the page.
 async function next(page,path,route){
  await page.goto(site+path)
  const link=page.locator(`main a[href^="/app/${route}/"]`).first();await link.waitFor()
  return new URL(await link.getAttribute('href'),site).pathname
 }
 const all={
  async 'sell, deliver and get paid'(page){
   const order=await make(page,'orders',{sor_acc_fk:customer,'order_lines[0][sol_prd_fk]':one,'order_lines[0][sol_quantity]':2})
   await press(page,order,'book_order');await press(page,order,'release_order');await says(order,{sor_status:'Released'})
   await press(page,order,'deliver_order');await says(order,{sor_status:'Delivered'})
   const invoice=await next(page,order,'invoices'),{inv_status}=await read(invoice)
   if(inv_status==='Draft')await press(page,invoice,'post_invoice')
   await press(page,invoice,'collect_invoice');await says(invoice,{inv_status:'Paid',inv_balance:0})
  },
  async 'buy, receive and pay'(page){
   const purchase=await make(page,'purchases',{'purchase_lines[0][pul_prd_fk]':one,'purchase_lines[0][pul_quantity]':3})
   // Somebody else has to approve it.
   const buyer=await colleague();await press(buyer,purchase,'approve_purchase');await buyer.context().close();await says(purchase,{pur_status:'Approved'})
   await press(page,purchase,'receive_purchase');await says(purchase,{pur_status:'Received'})
   const bill=await next(page,purchase,'bills')
   if((await read(bill)).bil_status==='Draft')await press(page,bill,'post_bill')
   await press(page,bill,'settle_bill');await says(bill,{bil_status:'Paid',bil_balance:0})
  },
  async 'sell at the till'(page){
   await page.goto(site+'/app/till')
   const drawer=page.locator('form[action$="/open_till"]').first()
   if(await drawer.count())saved(await send(page,drawer))
   const form=page.locator('#tillform')
   await form.locator(`[data-take][data-title="${one}"]`).click()
   await form.locator(`[data-take][data-title="${one}"]`).click()
   await form.locator('[data-pay]').click()
   await form.locator('[data-tender][data-first]').click()
   saved(await send(page,form,'[data-finish]'))
   await page.waitForURL(/sale=\d+/)
   await says('/app/sales/'+new URL(page.url()).searchParams.get('sale'),{tsl_status:'Paid',tsl_units:2})
   // A gift card, that pays for the next sale.
   const cart=async(page,title,worth)=>{
    await page.goto(site+'/app/till')
    const form=page.locator('#tillform')
    await form.locator(`[data-take][data-title="${title}"]`).click()
    if(worth){await form.locator('[name$="[tsn_worth]"]').filter({visible:true}).fill(worth);await form.locator('[data-pay]').filter({hasText:worth}).waitFor()}
    await form.locator('[data-pay]').click()
    return form
   }
   let sale=await cart(page,'Gift card','50')
   await sale.locator('[data-tender][data-first]').click();saved(await send(page,sale,'[data-finish]'))
   await page.waitForURL(/sale=\d+/)
   const number=await page.locator('.newcards strong').first().textContent(),bought=page.url()
   sale=await cart(page,one)
   await sale.locator('[data-tender]').filter({hasText:'Gift card'}).click();await sale.locator('[data-code]').filter({visible:true}).fill(number)
   await sale.locator('[data-finish]:not(:disabled)').waitFor();saved(await send(page,sale,'[data-finish]'))
   await page.waitForURL(url=>/sale=\d+/.test(url.href)&&url.href!==bought)
   await says('/app/sales/'+new URL(page.url()).searchParams.get('sale'),{tsl_status:'Paid',tsl_given:7.04,tsl_cash:0})
   const card=(await read('/app/gift_cards')).find(x=>x.gfc_name===number)
   await press(page,'/app/gift_cards/'+card.gfc_id,'cash_gift_card');await says('/app/gift_cards/'+card.gfc_id,{gfc_balance:0})
   // Without a connection the sale waits, and is booked once it is back.
   const away=await page.context().browser().newContext({viewport:{width:1280,height:900},extraHTTPHeaders:headers})
   try{
    const till=await away.newPage(),form=till.locator('#tillform'),bar=till.locator('[data-offline-bar]')
    till.setDefaultTimeout(15000)
    await till.goto(site+'/app/till');await form.waitFor();await till.waitForLoadState('networkidle')
    await away.setOffline(true)
    await form.locator(`[data-take][data-title="${one}"]`).click();await bar.filter({visible:true}).waitFor()
    await form.locator('[data-pay]').click();await form.locator('[data-tender][data-first]').click()
    await form.locator('[data-finish]').click();await till.locator('[data-offline-done]').filter({visible:true}).waitFor()
    if((await read('/app/offline_sales')).length)throw new Error('a sale came in without a connection')
    await away.setOffline(false)
    let came=[]
    for(let i=0;i<60&&!came.length;i++){await new Promise(r=>setTimeout(r,250));came=await read('/app/offline_sales')}
    if(!came.length)throw new Error('the sale did not come in after all')
    await says('/app/offline_sales/'+came[0].ofs_id,{ofs_status:'Booked',ofs_amount:7.04})
   }finally{await away.close()}
  },
  async 'quote and win'(page){
   const quote=await make(page,'quotes',{quo_acc_fk:customer,'quote_lines[0][qul_prd_fk]':one})
   await press(page,quote,'send_quote');await says(quote,{quo_status:'Sent'})
   await press(page,quote,'accept_quote');await says(quote,{quo_status:'Accepted'})
  },
  async 'turn a lead into a deal'(page){
   const lead=await make(page,'leads',{})
   await press(page,lead,'qualify_lead');await says(lead,{led_status:'Qualified'})
   await press(page,lead,'convert_lead',{opp_amount:500});await says(lead,{led_status:'Converted'})
   const deal=await next(page,lead,'opportunities')
   await press(page,deal,'win_deal');await says(deal,{opp_stage:'closedWon'})
  },
  async 'make a product'(page){
   const work=await make(page,'works',{wor_prd_made_fk:'Control box',wor_quantity:1})
   await press(page,work,'release_work');await says(work,{wor_status:'Released'})
   await press(page,work,'issue_materials')
   const parts=await page.locator('form[action$="/api/actions/log_work"] [name=wtm_wop_fk] option:not([value=""])').allTextContents()
   for(const part of parts)await press(page,work,'log_work',{wtm_wop_fk:part,wtm_hours:1,wtm_good:1})
   await press(page,work,'finish_work',{out_good:1});await says(work,{wor_status:'Finished'})
  },
  async 'let a supplier work with our material'(page){
   const sheet='Sheet '+word(),coated='Coated '+word(),who='Coater '+word()
   const supplier=await make(page,'suppliers',{sup_name:who})
   await make(page,'warehouses',{whs_name:'At '+who,whs_sup_fk:who})
   const product=await make(page,'products',{prd_name:sheet,prd_code:code(),prd_stocked:true})
   await press(page,product,'count_stock',{cnt_quantity:10,cnt_price:4})
   const made=await make(page,'products',{prd_name:coated,prd_code:code(),prd_stocked:true})
   const bom=await make(page,'boms',{bom_prd_made_fk:coated,'bom_lines[0][bml_prd_fk]':sheet,'bom_lines[0][bml_quantity]':1,'bom_operations[0][bmo_wks_fk]':'Packing'})
   await press(page,bom,'activate_bom')
   await press(page,made,'outsource_product',{prd_sup_work_fk:who,prd_fee:3})
   await press(page,made,'make_product',{wor_quantity:4});const work=await next(page,made,'works')
   if((await read(work)).wor_status==='Planned')await press(page,work,'release_work')
   await press(page,work,'send_materials');await says(work,{wor_to_send:0});await says(product,{prd_onhand:10,prd_free:6})
   await press(page,work,'receive_work',{mis_good:3});await says(work,{wor_finished:3,wor_wip:0});await says(product,{prd_onhand:7})
   await says(supplier,{sup_name:who})
  },
  async 'use the material of a customer'(page){
   const who='Owner '+word(),customer=await make(page,'accounts',{acc_name:who})
   const theirs=await make(page,'products',{prd_name:'Theirs '+word(),prd_code:code(),prd_stocked:true,prd_acc_fk:who,prd_theirs:true,prd_cost:0})
   await press(page,customer,'receive_supplied',{'customer_goods_lines[0][cgl_quantity]':5});await says(theirs,{prd_onhand:5,prd_brought:5,prd_worth:0})
   await press(page,customer,'return_supplied',{'customer_goods_lines[0][cgl_quantity]':2});await says(theirs,{prd_onhand:3,prd_given_back:2,prd_worth:0})
   await page.goto(site+'/app/subcontracting');await page.getByText(who).first().waitFor()
  },
  async 'move stock'(page){
   const move=await make(page,'transfers',{trf_whs_from_fk:'Main warehouse',trf_whs_to_fk:'Reno depot','transfer_lines[0][tfl_prd_fk]':one,'transfer_lines[0][tfl_quantity]':1})
   await press(page,move,'send_transfer');await says(move,{trf_status:'In transit'})
   await press(page,move,'receive_transfer');await says(move,{trf_status:'Received'})
  },
  async 'count stock'(page){
   await press(page,'/app/products/9','count_stock',{cnt_quantity:31,cnt_reason:undefined})
  },
  async 'ask for leave'(page){
   const leave=await make(page,'leave',{lea_from:monday(-100),lea_until:monday(-100)})
   await press(page,leave,'approve_leave');await says(leave,{lea_status:'Approved'})
  },
  async 'claim expenses'(page){
   const claim=await make(page,'expense_claims',{'expense_lines[0][exl_exk_fk]':undefined,'expense_lines[0][exl_name]':'Lunch','expense_lines[0][exl_amount]':12})
   await press(page,claim,'hand_in_claim');await says(claim,{exc_status:'Handed in'})
   await press(page,claim,'approve_claim');await says(claim,{exc_status:'Approved'})
   await press(page,claim,'book_claim');await says(claim,{exc_status:'Booked'})
  },
  async 'write down hours'(page){
   const {sum}=await hours(),time=await make(page,'time',{tim_prj_fk:undefined,tim_hours:1.5})
   await says(time,{tim_hours:1.5})
   if((await hours()).sum!==sum+1.5)throw new Error('the hours do not add up')
  },
  async 'hire somebody'(page){
   const who=await make(page,'applicants',{cnd_email:'test@example.com'})
   await press(page,who,'shortlist_applicant');await says(who,{cnd_status:'Shortlisted'})
   await press(page,who,'plan_interview',{itv_date:monday(20)});await says(who,{cnd_status:'Interview'})
   await press(page,who,'make_offer',{jof_start:monday(60),jof_until:day(30),jof_salary:3000});await says(who,{cnd_status:'Offer'})
   const offer=await next(page,who,'job_offers')
   await press(page,offer,'send_job_offer');await press(page,offer,'accept_job_offer');await press(page,offer,'hire_applicant');await says(who,{cnd_status:'Hired'})
  },
  async 'pay wages'(page){
   const run=await make(page,'pay_runs',{pyr_until:'2027-01-31'})
   if((await read(run)).pyr_status==='Draft')await press(page,run,'prepare_run').catch(()=>{})
   await press(page,run,'approve_run');await says(run,{pyr_status:'Approved'})
  },
  async 'plan and publish a shift'(page){
   const shift=await make(page,'work_shifts',{wsh_date:monday(40)})
   await press(page,shift,'publish_shift');await says(shift,{wsh_status:'Published'})
  },
  async 'help a customer'(page){
   const issue=await make(page,'issues',{iss_acc_fk:customer})
   await press(page,issue,'take_issue');await press(page,issue,'solve_issue');await says(issue,{iss_status:'Solved'})
  },
  async 'work on a project'(page){
   const project=await make(page,'projects',{}),task=await make(page,'tasks',{})
   await press(page,project,'report_project',{pup_text:'On our way'});await press(page,project,'activate_project');await press(page,project,'complete_project');await says(project,{prj_status:'Completed'})
   await press(page,task,'cancel_task');await says(task,{tsk_stage:'Cancelled'})
  },
  async 'keep an asset'(page){
   const asset=await make(page,'assets',{ast_price:900})
   await press(page,asset,'start_asset');await says(asset,{ast_status:'In use'})
   const job=await make(page,'asset_jobs',{})
   await press(page,job,'take_job');await press(page,job,'finish_job');await says(job,{job_status:'Done'})
  },
  async 'count the assets'(page){
   await make(page,'assets',{ast_price:900}).then(asset=>press(page,asset,'start_asset'))
   const count=await make(page,'asset_counts',{})
   await press(page,count,'start_asset_count')
   const {aco_all}=await read(count);if(!aco_all)throw new Error('there is nothing to count')
   await page.goto(site+count);await page.getByText('Something differs').first().click()
   await press(page,'','lost_asset',{aci_note:'Nobody has seen it'});await says(count,{aco_missing:1})
   for(let n=1;n<aco_all;n++){await press(page,count,'found_asset');await says(count,{aco_done:n+1})}
   await press(page,count,'finish_asset_count');await says(count,{aco_status:'Finished',aco_open:0})
  },
  async 'send an asset back to its supplier'(page){
   const name='Drill '+word();const product=await make(page,'products',{prd_name:name,prd_code:name.replace(' ','-').toUpperCase()})
   await page.goto(site+product+'?tab=edit');const form=page.locator('form[action*="/actions/products/"]').filter({has:page.locator('[name=prd_asc_fk]')}).first()
   await fill(page,form,{prd_lac_buy_fk:'Equipment',prd_asc_fk:'Computers'});saved(await send(page,form))
   const purchase=await make(page,'purchases',{'purchase_lines[0][pul_prd_fk]':name,'purchase_lines[0][pul_quantity]':1,'purchase_lines[0][pul_price]':900})
   const buyer=await colleague();await press(buyer,purchase,'approve_purchase');await buyer.context().close()
   await press(page,purchase,'receive_purchase')
   const {ast_id}=(await rows('/app/assets')).find(x=>x.ast_name===name)||{};if(!ast_id)throw new Error('there is no asset')
   const asset='/app/assets/'+ast_id
   await press(page,asset,'return_asset',{ret_reason:'Broken on arrival'});await says(asset,{ast_status:'Returned'})
  },
  async 'give everybody a yearly pay statement'(page){
   const year=await make(page,'pay_years',{pye_name:'2026',pye_from:'2026-01-01',pye_until:'2026-12-31'})
   await press(page,year,'prepare_year');if(!(await read(year)).pye_count)throw new Error('nobody has a statement')
   await press(page,year,'publish_year');await says(year,{pye_status:'Published'})
  },
  async 'recall a delivery of a supplier'(page){
   const name='Valve '+word(),number='V-'+word();const product=await make(page,'products',{prd_name:name,prd_code:name.replace(' ','-').toUpperCase(),prd_stocked:true})
   await press(page,product,'track_product',{prd_track:'Batch'})
   const purchase=await make(page,'purchases',{'purchase_lines[0][pul_prd_fk]':name,'purchase_lines[0][pul_quantity]':6,'purchase_lines[0][pul_price]':5})
   const buyer=await colleague();await press(buyer,purchase,'approve_purchase');await buyer.context().close()
   await press(page,purchase,'receive_purchase',{'receipt_lines[0][rcl_numbers]':number})
   const receipt=await next(page,purchase,'receipts')
   await page.goto(site+'/app/trace');await page.fill('[name=code]',number);await page.press('[name=code]','Enter');await page.waitForURL(/code=/)
   if(!(await page.locator('main').innerText()).includes(name))throw new Error('the trace does not find the batch')
   await press(page,receipt,'recall_receipt',{rca_reason:'It leaks',rca_text:'Stop using it.'})
   const lot=(await rows('/app/lots')).find(x=>x.lot_name===number);if(lot?.lot_status!=='Recalled')throw new Error('the batch is '+lot?.lot_status)
   await says(product,{prd_onhand:6,prd_free:0})
  },
  async 'report and close a problem'(page){
   const problem=await make(page,'problems',{})
   await press(page,problem,'take_problem');await press(page,problem,'close_problem');await says(problem,{prb_status:'Closed'})
  },
  async 'bill a subscription'(page){
   const plan=await make(page,'recurring_invoices',{rin_acc_fk:customer,rin_next:day(10)})
   await press(page,plan,'make_invoice');const invoice=await next(page,plan,'invoices')
   if(!(await read(invoice)).inv_amount)throw new Error('the invoice is empty')
  },
  async 'book an entry'(page){
   const entry=await make(page,'postings',{'posting_lines[0][jln_lac_fk]':'Cash','posting_lines[0][jln_debit]':5,'posting_lines[1][jln_lac_fk]':'Savings','posting_lines[1][jln_credit]':5})
   await says(entry,{jrn_status:'Posted',jrn_amount:5})
  },
  async 'file a tax return'(page){
   const tax=await make(page,'tax_returns',{txr_until:'2024-01-31'})
   await press(page,tax,'file_return');await says(tax,{txr_status:'Settled'})
  },
  async 'write to a colleague'(page){
   await page.goto(site+'/app/channels/1');const form=page.locator('#talk-channels-1'),text='Hello '+word()
   await fill(page,form,{text});saved(await send(page,form,'[value=post]'))
   await page.locator('main').getByText(text).first().waitFor()
  },
  async 'plan a meeting'(page){
   await page.goto(site+'/app/calendar');await page.locator('[data-plan-meeting]').click()
   const form=page.locator('.meetingform').filter({visible:true}),name='Talk '+word()
   await fill(page,form,{title:name,date:day(0),from:'10:00',until:'11:00'});saved(await send(page,form))
   await page.locator('main').getByText(name).first().waitFor()
  },
  async 'write a document'(page){
   await page.goto(site+'/app/documents');const form=page.locator('form[action="/actions/documents"]').first();await open(page,form)
   saved(await send(page,form));await page.waitForURL(/documents\/\d+/)
   const text=page.locator('main [contenteditable=true]').last();await text.click();const said='Written '+word();await page.keyboard.type(said);await page.waitForTimeout(1500)
   await page.reload();await page.locator('main').getByText(said).first().waitFor()
  },
  async 'split an initiative and fold the roadmap'(page){
   const large=code(),small=code()
   const top=await make(page,'initiatives',{ini_name:large}),id=top.split('/').pop()
   await page.goto(site+top);await page.locator(`a[href$="ini_ini_above_fk=${id}"]`).click()
   const form=page.locator('form[data-create=yes][action$="/actions/initiatives"]').first();await form.waitFor()
   await fill(page,form,{ini_name:small});saved(await send(page,form))
   await page.goto(site+'/app/roadmap')
   const below=page.locator('.goaltree a',{hasText:small}),fold=page.locator(`.goaltree [data-folds="${id}"]`)
   await below.waitFor();await fold.click();await below.waitFor({state:'detached'})
   await fold.click();await below.waitFor()
   // In the panel beside the page only the panel folds.
   const least=code();await make(page,'initiatives',{ini_name:least,ini_ini_above_fk:small})
   await page.goto(site+'/app/roadmap');await page.locator('.goaltree a',{hasText:large}).click()
   const inside=page.locator('dialog .goaltree a',{hasText:least}),shut=page.locator('dialog .goaltree [data-folds]').first()
   await inside.waitFor();await shut.click();await inside.waitFor({state:'detached'})
   if(!page.url().includes('/app/roadmap'))throw new Error('the page behind the panel changed to '+page.url())
   await shut.click();await inside.waitFor()
  },
  async 'suggest other words in a document'(page){
   await page.goto(site+'/app/documents');const form=page.locator('form[action="/actions/documents"]').first();await open(page,form)
   saved(await send(page,form));await page.waitForURL(/documents\/\d+/)
   const text=page.locator('main [contenteditable=true]').last(),said='Written '+word(),better='Better '+word();await text.click();await page.keyboard.type(said);await page.waitForTimeout(1500)
   await page.locator('.bk-block .bk-body').first().dblclick({position:{x:12,y:10}});await page.locator('.bk-text-bar button').last().click()
   await page.locator('.bk-remark .bk-other').click();await page.locator('.bk-remark [name=proposal]').fill(better);await page.locator('.bk-remark footer button').last().click()
   await page.locator('.suggestion button[value=take]').click();await text.getByText(better).waitFor()
   await page.reload();await page.locator('main [contenteditable=true]').getByText(better).waitFor()
  },
  async 'sell with a coupon'(page){
   const offer=await make(page,'promotions',{prm_percent:10,prm_coded:true}),code=word()
   const {prm_name}=await read(offer),coupon=await make(page,'coupons',{cpn_code:code,cpn_prm_fk:prm_name})
   await says(coupon,{cpn_code:code.toUpperCase()})
   const order=await make(page,'orders',{sor_acc_fk:customer,'order_lines[0][sol_prd_fk]':one,'order_lines[0][sol_quantity]':10,sor_cpn_fk:code.toUpperCase()})
   const usual=await make(page,'orders',{sor_acc_fk:customer,'order_lines[0][sol_prd_fk]':one,'order_lines[0][sol_quantity]':10})
   const less=(await read(order)).sor_subtotal,all=(await read(usual)).sor_subtotal
   if(!(less<all))throw new Error(`the coupon takes nothing off: ${less} and ${all}`)
  },
  async 'sell a bundle and give more discount in steps'(page){
   const bundle=await make(page,'bundles',{bnd_price:100,'bundle_lines[0][bnl_prd_fk]':'Vehicle dock','bundle_lines[0][bnl_quantity]':2}),{bnd_name}=await read(bundle)
   await page.goto(`${site}/app/create?resource=orders`)
   const form=page.locator('form[data-create=yes][action$="/actions/orders"]').first(),at=page.url()
   await put(page,field(form,'sor_name'),word());await put(page,field(form,'sor_acc_fk'),customer)
   await page.getByRole('button',{name:'Add a bundle'}).click()
   const box=page.locator('#bundle-order_lines')
   await box.locator('[data-bundled]').selectOption({label:bnd_name});await box.locator('[data-fill]').first().waitFor({state:'attached'})
   await box.locator('[data-times]').fill('3');await box.locator('[data-fill-lines]').click()
   await box.waitFor({state:'hidden'})
   saved(await send(page,form));await page.waitForURL(url=>url.href!==at)
   await says(new URL(page.url()).pathname,{sor_subtotal:300})
   await page.goto(`${site}/app/create?resource=promotions`)
   const offers=page.locator('form[data-create=yes][action$="/actions/promotions"]').first(),from=page.url()
   await offers.locator('[data-add-line]').click()
   await fill(page,offers,{prm_percent:30,prm_buy:5,prm_prd_fk:'Steel offcuts','promotion_steps[0][pms_buy]':10,'promotion_steps[0][pms_percent]':60})
   saved(await send(page,offers));await page.waitForURL(url=>url.href!==from)
   const deal=new URL(page.url()).pathname
   const order=await make(page,'orders',{sor_acc_fk:customer,'order_lines[0][sol_prd_fk]':'Steel offcuts','order_lines[0][sol_quantity]':10})
   const line=(await read(order)).order_lines[0],offer=await read(deal)
   if(line.sol_discount!==60||line.sol_promotion!==offer.prm_name)throw new Error(`the second step gives ${line.sol_discount}%`)
  },
  async 'give a quote and an invoice to another customer'(page){
   // What the first customer brought goes, and the total follows.
   const first=word()+' Exempt',second=word()+' Taxed',other=(await rows('/app/terms')).find(x=>x.ter_id!==1).ter_name
   await make(page,'accounts',{acc_name:first,acc_txc_own_fk:'Exempt',acc_ter_usual_fk:other});await make(page,'accounts',{acc_name:second})
   for(const [route,p,line] of [['quotes','quo','quote_lines[0][qul_prd_fk]'],['invoices','inv','invoice_lines[0][ivl_prd_fk]']]){
    const at=await make(page,route,{[p+'_acc_fk']:first,[line]:'Installation'})
    if(!(await read(at))[p+'_txc_fk'])throw new Error('it did not take the tax of the customer')
    await page.goto(site+at)
    const form=page.locator(`form[data-calculate=${route}]`).first(),link=field(form,p+'_acc_fk')
    await open(page,link);await put(page,link,second)
    // The page asks the server what the second one brings.
    for(let i=0;i<30&&await field(form,p+'_ter_fk').inputValue()!=='1';i++)await page.waitForTimeout(200)
    saved(await send(page,form));await says(at,{[p+'_txc_fk']:null,[p+'_ter_fk']:1})
   }
  },
  async 'choose another customer while the page still works out the first'(page){
   const first=word()+' Exempt',second=word()+' Taxed'
   const other=(await rows('/app/terms')).find(x=>x.ter_id!==1).ter_name
   await make(page,'accounts',{acc_name:first,acc_txc_own_fk:'Exempt',acc_ter_usual_fk:other});await make(page,'accounts',{acc_name:second})
   const at=await make(page,'quotes',{quo_acc_fk:first,'quote_lines[0][qul_prd_fk]':'Installation'});await page.goto(site+at)
   const form=page.locator('form[data-calculate=quotes]').first();await page.waitForTimeout(500)
   // The answer about the first customer comes just after the second is chosen.
   let go,asked;const held=new Promise(done=>go=done),started=new Promise(done=>asked=done)
   await page.route('**/query/calculate',async route=>{asked();await held;await route.continue().catch(()=>{})})
   await put(page,field(form,'quo_name'),'Another name');await started
   await put(page,field(form,'quo_acc_fk'),second);go()
   await page.waitForTimeout(600);saved(await send(page,form));await says(at,{quo_txc_fk:null,quo_ter_fk:1})
  },
  async 'split a deal'(page){
   const deal=await make(page,'opportunities',{opp_acc_fk:customer,opp_amount:1000})
   await press(page,deal,'split_deal',{opp_name:'Later part',opp_amount:400});await says(deal,{opp_amount:600})
  },
  async 'make one customer of two, and two again'(page){
   const keep=await make(page,'accounts',{}),other=await make(page,'accounts',{}),id=x=>x.split('/').at(-1),{acc_name}=await read(other)
   await page.goto(`${site}/app/merge?resource=accounts&keep=${id(keep)}&other=${id(other)}`)
   const form=page.locator('form.mergeform').first(),is=url=>path=>path.pathname===url
   saved(await send(page,form,'button.primary'));await page.waitForURL(is(keep))
   await page.goto(`${site}/app/merge?resource=accounts&undo=${id(other)}`)
   saved(await send(page,form,'button.primary'));await page.waitForURL(is(other));await says(other,{acc_name})
  },
  // Somebody else saves something while a new document is being filled in.
  async 'keep what is typed when a colleague saves'(page){
   await page.goto(site+'/app/create?resource=orders')
   const form=page.locator('#document-orders')
   await fill(page,form,{sor_acc_fk:customer,'order_lines[0][sol_prd_fk]':one})
   const terms=field(form,'sor_ter_fk'),usual=await terms.inputValue(),other=await terms.evaluate(x=>[...x.options].find(o=>o.value&&o.value!==x.value).text)
   await put(page,terms,other);const chosen=await terms.inputValue()
   const second=await page.context().newPage();await make(second,'accounts',{});await second.close()
   await page.waitForTimeout(3000)
   if(chosen===usual||await terms.inputValue()!==chosen)throw new Error('the terms went back to the usual ones')
  },
  async 'make a dashboard with a number, a record and a period'(page){
   const [,made]=[await page.goto(site+'/app/dashboards'),await page.evaluate(async()=>(await(await fetch('/own-boards',{method:'POST',headers:{Accept:'application/json'},body:new URLSearchParams({name:'Step'})})).json()).id)]
   const at=site+`/app/dashboards?board=${made}&edit=yes`
   await page.goto(at);await page.getByRole('link',{name:'Add a number'}).click()
   await page.getByLabel('Find a list').fill('sales ord');await page.keyboard.press('Enter')
   await page.getByRole('button',{name:'Put it on the dashboard'}).click()
   await page.getByLabel('Name on the dashboard').fill('How many');await page.keyboard.press('Enter')
   await page.waitForURL(/dashboards.*edit=yes/);await page.getByRole('heading',{name:'How many'}).waitFor()
   await page.getByRole('button',{name:'Add a record'}).click()
   await page.getByLabel('Name or number').fill('northwind');await page.locator('[data-found-records] button',{hasText:'ACC-1'}).first().click()
   await page.locator('.cardrecord a',{hasText:'ACC-1'}).waitFor()
   // A chart keeps a period of its own when the whole dashboard gets another.
   await page.evaluate(id=>fetch('/own-boards/'+id,{method:'POST',body:new URLSearchParams({query:'on=orders&by=sor_booked:month&dated=sor_booked',title:'By month'})}),made)
   await page.goto(at);await page.getByRole('button',{name:'Change: By month'}).click()
   await page.locator('[id^=tile-set-]:popover-open').getByRole('button',{name:'This year'}).click()
   const month=page.locator('.tile',{hasText:'By month'});await month.locator('header small',{hasText:'This year'}).waitFor()
   await page.goto(site+`/app/dashboards?board=${made}&period=lastMonth`)
   await month.locator('header small',{hasText:'This year'}).waitFor()
  },
  async 'hear of a customer like the one that is written down'(page){
   await page.goto(site+'/app/create?resource=suppliers')
   const name=await page.evaluate(async()=>(await(await fetch('/api/suppliers')).json())[0].sup_name),box=page.locator('[data-alike=suppliers]')
   await page.locator('form.editor [name=sup_name]').pressSequentially(name.toUpperCase()+' Ltd.')
   await box.getByRole('link',{name}).waitFor()
   await page.locator('form.editor [name=sup_name]').fill('Quite another name');await box.waitFor({state:'hidden'})
   const two=await page.evaluate(async()=>(await(await fetch('/api/accounts/3')).json()).acc_name)
   await page.goto(site+'/app/accounts/2?tab=edit');await page.locator('form.editor [name=acc_name]').fill(two)
   const at=await page.locator('[data-alike=accounts]').getByRole('link',{name:'Make one of both'}).getAttribute('href')
   await page.goto(site+at);await page.getByRole('heading',{name:/^Make one .* of two$/}).waitFor()
  },
  async 'arrange a printed document and see it before saving'(page){
   await page.goto(site+'/app/own_prints');await page.getByRole('navigation',{name:'Documents'}).getByRole('link',{name:'Invoices'}).click();await page.waitForURL(/of=invoices/)
   const paper=page.locator('[data-design-preview]'),form=page.locator('form[data-design]')
   await paper.getByText('Payment terms').waitFor()
   await form.getByLabel('Title').fill('Tax invoice');await form.getByLabel('Show Payment terms').uncheck()
   await form.getByRole('button',{name:'Move Unit price up'}).click()
   await form.getByRole('button',{name:'Add a text'}).click();await form.getByLabel('Your own text').fill('This is ');await form.getByLabel('Fill in a field').selectOption('Number')
   await paper.getByRole('heading',{name:'Tax invoice'}).waitFor();await paper.getByText('Payment terms').waitFor({state:'detached'});await paper.getByText(/This is INV-\d+/).waitFor()
   const heads=await paper.locator('table').first().locator('th').allTextContents();if(heads.indexOf('Unit price')>heads.indexOf('Quantity'))throw new Error('the columns are '+heads)
   await form.getByRole('button',{name:'Save',exact:true}).click();await page.getByRole('button',{name:'As usual again'}).waitFor()
   await page.goto(site+'/print/invoices/1');await page.getByRole('heading',{name:'Tax invoice'}).waitFor()
   await page.goto(site+'/app/own_prints?of=invoices');await page.getByRole('button',{name:'As usual again'}).click();await page.getByRole('button',{name:'As usual again'}).waitFor({state:'detached'})
   await page.goto(site+'/print/invoices/1');await page.getByRole('heading',{name:'Invoice',exact:true}).waitFor()
  },
  async 'draw on a timeline what waits for what, and keep the first plan'(page){
   await page.goto(site+'/app/projects/1?tab=plan');await page.locator('[data-plan-scroll][data-ready]').waitFor();const bar=name=>page.locator(`[data-span][data-title="${name}"]`)
   const lines=await page.locator('.follow').count(),from=bar('Prepare the floor'),to=bar('Load test').locator('[data-bar]')
   await from.hover();const a=await from.locator('[data-from-bar]').boundingBox(),z=await to.boundingBox()
   await page.mouse.move(a.x+a.width/2,a.y+a.height/2);await page.mouse.down();await page.mouse.move(z.x-20,z.y,{steps:4});await page.mouse.move(z.x+8,z.y+8,{steps:4})
   await page.getByText('Load test waits for Prepare the floor').waitFor()
   const answer=page.waitForResponse(r=>r.url().endsWith('/api/relations/tasks')&&r.request().method()==='POST');await page.mouse.up();if(!(await answer).ok())throw new Error(await (await answer).text())
   await page.waitForFunction(n=>document.querySelectorAll('.follow').length===n,lines+1)
   await page.getByRole('link',{name:'Critical path'}).click();await page.locator('.plan.chain .critical [data-bar]').first().waitFor()
   await page.getByText('later than the first plan').first().waitFor()
   await page.getByRole('button',{name:'First plan'}).click();await page.getByRole('button',{name:'Keep the dates of today'}).click();await page.getByText('As in the first plan').waitFor()
   await page.goto(site+'/app/tasks/224');const gap=page.getByLabel('Days in between: Blocked by Prepare the floor');await gap.fill('3');await page.locator('.tiegap').getByRole('button',{name:'Save'}).click()
   await page.getByText('Changed the days between this and TSK-222 to 3').first().waitFor();if(await gap.inputValue()!=='3')throw new Error('the days are '+await gap.inputValue())
   await page.getByRole('button',{name:'Remove: Blocked by Prepare the floor'}).click();await page.getByRole('button',{name:'Remove: Blocked by Prepare the floor'}).waitFor({state:'detached'})
  },
  async 'find who changed a field, in all lists'(page){
   await page.goto(site+'/app/changes');await page.getByRole('heading',{name:'Changes',exact:true}).waitFor()
   await page.evaluate(async()=>{const x=await(await fetch('/api/accounts/2')).json();const r=await fetch('/api/accounts/2',{method:'PATCH',headers:{'Content-Type':'application/json'},body:JSON.stringify({acc_version:x.acc_version,acc_city:'Stepford'})});if(!r.ok)throw Error(await r.text())})
   await page.goto(site+'/app/accounts/2');await page.getByRole('link',{name:'Search all changes'}).click()
   await page.locator('.changefind select[name=field]').selectOption('acc_city');await page.waitForURL(/field=acc_city/)
   await page.locator('.changelog .event',{hasText:'Stepford'}).first().waitFor()
   await page.getByRole('link',{name:'Clear'}).click();await page.getByPlaceholder('A name, number or value').fill('stepford');await page.keyboard.press('Enter')
   await page.waitForURL(/words=stepford/);await page.locator('.changelog .event',{hasText:'Stepford'}).first().waitFor()
  },
  async 'add a set of lists and take it away again'(page){
   const shelf=page.locator('.addonlist>li',{hasText:'Visitors'})
   await page.goto(site+'/app/add_ons');await shelf.getByRole('link',{name:'Look'}).click()
   await page.getByText('What it brings').waitFor();await page.getByRole('button',{name:'Add this'}).click()
   await shelf.getByText('In use',{exact:true}).waitFor()
   // What it brought goes to somebody else as a file.
   const make=page.locator('[data-addon-make]');await make.getByLabel('Name',{exact:true}).fill('Reception')
   await make.getByRole('checkbox',{name:/^Visitors/}).check()
   const [file]=await Promise.all([page.waitForEvent('download'),make.getByRole('button',{name:'Download the file'}).click()])
   if(file.suggestedFilename()!=='reception.json')throw new Error(file.suggestedFilename())
   await shelf.getByRole('button',{name:'Take away'}).first().click()
   await page.locator('form:popover-open button.primary').click();await shelf.getByText('Taken away').waitFor()
  },
  async 'add what somebody else made'(page){
   await page.goto(site+'/app/add_ons');await page.getByRole('button',{name:/^Look (what there is|again)$/}).click();await page.getByText('Tool room').first().waitFor()
   await page.getByRole('searchbox',{name:'Search add-ons of others'}).fill('tool');await page.getByRole('button',{name:'Search',exact:true}).click()
   await page.getByRole('button',{name:'Look at Tool room'}).click()
   // Everything that it does is there before it happens.
   await page.getByText('Nobody here checked who made this.').waitFor();await page.getByText('Has to be filled in').waitFor()
   await page.getByRole('button',{name:'Add this'}).click()
   const shelf=page.locator('.addonlist>li',{hasText:'Tool room'}).first();await shelf.getByText('In use',{exact:true}).waitFor()
   await shelf.getByRole('button',{name:'Take away'}).first().click()
   await page.locator('form:popover-open button.primary').click();await shelf.getByText('Taken away').waitFor()
  },
  async 'refuse a record by a rule of your own'(page){
   await page.goto(site+'/app/save_rules');await page.getByRole('link',{name:'Make a rule'}).first().click()
   await page.getByRole('link',{name:'Keep leads within reach'}).click()
   const say='Reach '+word();await page.getByLabel('What people read').fill(say)
   await page.getByRole('button',{name:'Show which records'}).click();await page.getByText('Records that break this rule now:').waitFor()
   const form=page.url()
   await Promise.all([page.waitForResponse(r=>r.url().endsWith('/api/save-rules')&&r.request().method()==='POST'),page.getByRole('button',{name:'Save and switch on'}).click()]);await page.waitForURL(to=>to.href!==form,{waitUntil:'load'});await page.getByText('Email is empty and Phone is empty').waitFor()
   try{
    await page.goto(site+'/app/create?resource=leads')
    await page.getByLabel('Company',{exact:true}).fill('Nobody '+word());await page.getByRole('button',{name:'Create lead'}).click()
    await page.getByText(say).first().waitFor()
    await page.getByLabel('Phone',{exact:true}).fill('555 0100');await page.getByRole('button',{name:'Create lead'}).click()
    await page.waitForURL(/leads\/\d+/)
   }finally{
    await page.goto(site+'/app/save_rules');await page.getByRole('link',{name:say}).click()
    await page.getByRole('button',{name:'Delete'}).first().click();await page.locator('#rule-gone:popover-open button.danger').click()
    await page.waitForURL(path=>path.pathname.endsWith('/save_rules')&&!path.search);if(await page.getByText(say).count())throw new Error('the rule is still there')
   }
  },
  async 'work through a list on a phone'(page){
   const out=await page.context().browser().newContext({viewport:{width:390,height:844},hasTouch:true,extraHTTPHeaders:headers}),phone=await out.newPage();phone.setDefaultTimeout(10000)
   try{
    // No list is wider than the screen, and the value that counts stands in sight.
    for(const path of ['orders','invoices','contacts','products','stock','tasks','bills','purchases','accounts','opportunities','ledger','asset_register','service','outcomes','aging','away','sales_figures','dashboards','balance','cash_flow']){
     await phone.goto(site+'/app/'+path);await phone.locator('main h1').first().waitFor()
     const wide=await phone.evaluate(()=>[document.documentElement,...document.querySelectorAll('.scroll,.sheet')].filter(x=>x.scrollWidth>x.clientWidth+1).map(x=>x.className||'page'))
     if(wide.length)throw new Error(`${path} scrolls sideways: ${wide}`)
    }
    const made=(await make(page,'products',{prd_name:'Card '+word(),prd_code:code().toUpperCase(),prd_price:12})),id=made.split('/').at(-1),{prd_name}=await read(made)
    await phone.goto(site+'/app/products?q='+encodeURIComponent(prd_name))
    const card=phone.locator(`tr[data-key="${id}"]`),price=card.locator('td').filter({hasText:'12.00'})
    await card.locator('[data-card-edit]').tap();await price.locator('[data-edit-field]').tap()
    const input=card.locator('.bk-inline input:not([type=hidden])');await input.fill('15');await input.press('Enter')
    await card.getByText('15.00').waitFor();await says(made,{prd_price:15})
    // The card is still open for the next value, and one tap closes it.
    await card.locator('[data-card-edit][aria-expanded=true]').tap()
    if(await card.locator('[data-edit-field]').count())throw new Error('the card stays open')
    await card.locator('[data-pick]').tap()
    if(await phone.locator('[data-selected]').textContent()!=='1')throw new Error('the card is not selected')
    await phone.locator('[data-unpick]').tap();await card.locator('.rowtitle').tap()
    await phone.waitForURL(url=>url.href.includes('products/'+id))
   }finally{await out.close()}
  },
  async 'inspect stock and accept it'(page){
   const name='Lamp '+word(),plan='Incoming tablets'
   const product=await make(page,'products',{prd_name:name,prd_code:code(),prd_stocked:true})
   await press(page,product,'count_stock',{cnt_quantity:30,cnt_price:4})
   await press(page,product,'inspect_stock',{ins_quantity:30,ins_cpl_fk:plan})
   const id=(await (await fetch(site+'/api/inspections',{headers:{...headers,Accept:'application/json'}})).json()).find(x=>x.ins_name===name).ins_id,path='/app/inspections/'+id
   await page.goto(site+path);await page.getByText('Look at 3 of the 30 units').waitFor()
   const sheet=page.locator('form.checksheet')
   await sheet.locator('.passfail [value=Fail]').first().check();await sheet.locator('[data-answers]').click()
   if(await sheet.locator('input[value=Fail]:checked').count()!==1||await sheet.locator('input[value=Pass]:checked').count()!==1)throw new Error('an answer was changed, or one is still open')
   await sheet.locator('.verdict[data-value=Fail]').waitFor()
   await sheet.locator('.passfail [value=Pass]').first().check();await sheet.locator('.measure input').fill('80');await sheet.locator('.verdict[data-value=Pass]').nth(2).waitFor()
   saved(await send(page,sheet));await press(page,path,'accept_inspection');await says(path,{ins_status:'Accepted',ins_accepted:30})
  },
  async 'photograph a check and cancel the inspection'(page){
   const name='Lamp '+word(),product=await make(page,'products',{prd_name:name,prd_code:code(),prd_stocked:true})
   await press(page,product,'count_stock',{cnt_quantity:5,cnt_price:4})
   await press(page,product,'inspect_stock',{ins_quantity:5,ins_cpl_fk:'Incoming tablets'})
   const id=(await (await fetch(site+'/api/inspections',{headers:{...headers,Accept:'application/json'}})).json()).find(x=>x.ins_name===name).ins_id,path='/app/inspections/'+id
   const picture={name:'crack.png',mimeType:'image/png',buffer:Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==','base64')}
   await page.goto(site+path)
   // What somebody wrote or chose, and did not save, stays when a photo goes up.
   const row=page.locator('.checkrows li').first(),note=row.locator('.checknote'),letter=page.locator('form[data-attach]').first()
   await note.fill('Scratch at the edge');await letter.locator('input[type=file]').setInputFiles({name:'later.txt',mimeType:'text/plain',buffer:Buffer.from('later')});await letter.locator('[data-chosen]').getByText('later.txt').waitFor()
   const [asked]=await Promise.all([page.waitForEvent('filechooser'),row.locator('[data-choose]').click()]);await asked.setFiles([picture])
   await row.locator('.photo img').waitFor()
   if(await note.inputValue()!=='Scratch at the edge')throw new Error('the remark is gone')
   await letter.locator('[data-chosen]').getByText('later.txt').waitFor()
   if(await page.locator('#files .file').count())throw new Error('the photo is with the record as well')
   await row.locator('.photo').hover();await row.locator('.photo button').click();await page.locator('.actionbox:popover-open [value=remove]').click()
   await row.locator('.photo').waitFor({state:'detached'})
   await press(page,path,'cancel_inspection');await says(path,{ins_status:'Cancelled'})
  },
  async 'move a problem over the board'(page){
   const name='Dent '+word(),problem=await make(page,'problems',{prb_name:name,prb_severity:'Minor'}),id=problem.split('/').at(-1)
   const card=page.locator(`.card[data-key="${id}"]`),lane=x=>page.locator(`[data-lane="${x}"]`)
   const drop=async(to,action,values)=>{
    await page.goto(site+'/app/problems?mode=board');await card.dragTo(lane(to))
    const form=page.locator(`#${action}-${id}`);await form.waitFor();await fill(page,form,values);saved(await send(page,form))
   }
   await drop('In progress','take_problem',{});await says(problem,{prb_status:'In progress'})
   // The cause is written down while somebody works on it.
   await page.goto(site+problem);const why=page.locator('[data-name=prb_why]');await why.locator('[data-edit-field]').click({force:true})
   await why.locator('textarea').fill('The box was too thin');await page.locator('h1').first().click();await says(problem,{prb_why:'The box was too thin'})
   await drop('Closed','close_problem',{prb_cause:'Material',prb_action:'A thicker box'});await says(problem,{prb_status:'Closed',prb_why:'The box was too thin'})
   await drop('In progress','reopen_problem',{});await says(problem,{prb_status:'In progress'})
  },
  async 'let the exchange rates arrive'(page){
   const box=page.locator('#rates-box'),turn=async name=>{await page.locator('[popovertarget=rates-box]').click();await box.getByRole('button',{name}).click()}
   await page.goto(site+'/app/rates');await page.locator('[popovertarget=rates-box]').click()
   if(await box.locator('[value=AED]').isEnabled())throw new Error('a currency that is not published can be chosen')
   while(await box.locator('input:checked').count())await box.locator('input:checked').first().uncheck()
   await box.locator('[value=SEK]').check();await box.getByRole('button',{name:'Turn on'}).click()
   await page.getByText('ECB: 1 EUR = 1.1 USD = 11.5 SEK').waitFor();await page.getByText('SEK. The last ones are of').waitFor()
   await turn('Turn off');await page.locator('.ratesfeed .docstate').filter({hasText:'Off'}).waitFor()
  },
  async 'let a customer pay online and save the card'(page){
   const ask=async(form,name,values)=>{await fill(page,form,values);await form.locator(`button[value=${name}]`).click();await page.waitForLoadState('networkidle')}
   const connection=name=>page.locator('form[action="/api/payments/connection"]').filter({has:page.locator(`button[value=${name}]`)}).first()
   await page.goto(site+'/app/online');await ask(connection('key'),'key',{key:'sk_test_standinstandin1234'})
   await connection('settings').waitFor();await ask(connection('settings'),'settings',{opy_bnk_fk:undefined,opy_acc_fk:customer,tries:3,days:2})
   await page.getByText('can pay open invoices in the portal').waitFor()
   const mail=word()+'@customer.example',secret='seven quiet harbour lamps'
   const contact=await make(page,'contacts',{con_name:'Ann '+word(),con_email:mail,con_acc_fk:customer})
   const invited=await page.request.post(site+'/app/outsiders',{form:{person:contact.split('/').at(-1),do:'invite'},headers:{Accept:'text/html','Sec-Fetch-Site':'same-origin'}})
   const key=/\/portal\/join\?key=([^"]+)"/.exec(await invited.text())[1]
   const plan=await make(page,'recurring_invoices',{rin_acc_fk:customer,rin_auto:true,rin_next:day(3),'recurring_invoice_lines[0][rnl_name]':'Care','recurring_invoice_lines[0][rnl_price]':80})
   await press(page,plan,'make_invoice');const invoice=await next(page,plan,'invoices')
   const out=await page.context().browser().newContext({viewport:{width:390,height:844}}),phone=await out.newPage();phone.setDefaultTimeout(10000)
   try{
    await phone.goto(site+'/portal/join?key='+key)
    for(const x of await phone.locator('input[type=password]').all())await x.fill(secret)
    await phone.keyboard.press('Enter');await phone.locator('[name=login]').fill(mail);await phone.fill('input[type=password]',secret)
    await phone.keyboard.press('Enter');await phone.waitForURL(url=>!/join|login/.test(url.pathname))
    await phone.goto(site+invoice.replace('/app/','/portal/'));await phone.getByLabel('Save this card').check()
    await phone.locator('form[action$="/pay"] button').click();await phone.locator('button[value=card]').click()
    await phone.waitForURL(url=>url.pathname.startsWith('/portal/'));await says(invoice,{inv_status:'Paid',inv_balance:0})
    await phone.goto(site+plan.replace('/app/','/portal/'));await phone.getByText('pays each invoice on the day it is due').waitFor()
   }finally{await out.close()}
   const {rin_sca_fk:card}=await read(plan);await press(page,plan,'stop_saved_card')
   // A minute later it is gone at the provider as well.
   const {sca_status}=await read('/app/saved_cards/'+card)
   if(!['Being removed','Removed'].includes(sca_status))throw new Error('the card is '+sca_status)
  },
  async 'make a web form and let a visitor fill it in'(page){
   const campaign=await make(page,'campaigns',{cpg_name:word()}),name=word()
   const form=await make(page,'web_forms',{wfm_name:name,wfm_cpg_fk:Number(campaign.split('/').at(-1)),'form_questions[0][wfq_label]':'Your email','form_questions[0][wfq_kind]':'Email','form_questions[0][wfq_into]':'Email'})
   await press(page,form,'open_web_form')
   const address=await page.locator('.formlink a').getAttribute('href')
   const out=await page.context().browser().newContext({viewport:{width:390,height:844}}),phone=await out.newPage();phone.setDefaultTimeout(15000)
   const mail=word()+'@visitor.example'
   try{
    await phone.goto(new URL(new URL(address,site).pathname,site).href);await phone.getByRole('heading',{name}).waitFor()
    await phone.getByLabel('Your email').fill(mail);await phone.waitForTimeout(3500)
    await phone.getByRole('button',{name:'Send'}).click();await phone.waitForURL(url=>url.pathname.endsWith('/thanks'))
   }finally{await out.close()}
   const lead=(await rows('/app/leads')).find(x=>x.led_email===mail)
   if(!lead||lead.led_cpg_from_fk!==Number(campaign.split('/').at(-1)))throw new Error('the lead is '+JSON.stringify(lead))
  },
  async 'tell another system about an order'(page){
   const service=word();await page.goto(site+'/app/automations?tab=services')
   const saved=await page.request.post(site+'/app/api/automations'.replace('/app',''),{data:{op:'service-save',name:service,address:'https://shop.example.com/hook'},headers:{...headers,'Content-Type':'application/json'}})
   if(!saved.ok())throw new Error(await saved.text())
   await page.goto(site+'/app/automations?tab=events');await page.getByRole('link',{name:'New event'}).click()
   await page.locator('[data-rule-part=of]').selectOption('orders');await page.locator('[data-rule-event=orders]').waitFor()
   const name=word();await page.locator('[name=name]').fill(name);await page.locator('[data-rule-part=service]').selectOption({label:service})
   await page.locator('[data-rule-event=orders] input[value=sor_status]').check()
   const form=page.url(),answer=page.waitForResponse(r=>r.url().endsWith('/api/automations')&&r.request().method()==='POST')
   await page.getByRole('button',{name:'Save and switch on'}).click();if(!(await answer).ok())throw new Error(await (await answer).text())
   // The page goes on by itself. Another address before that breaks one of them off.
   await page.waitForURL(to=>to.href!==form,{waitUntil:'load'});await page.goto(site+'/app/automations?tab=events');await page.getByText(name).first().waitFor()
  },
  async 'choose something before the page is ready'(page){
   // On a slow connection a form shows before its scripts are there.
   await page.route('**/live.js*',async r=>{await new Promise(done=>setTimeout(done,1500));await r.continue()})
   await page.goto(site+'/app/automations?new=1',{waitUntil:'commit'});await page.locator('[data-rule-part=of]').selectOption('orders')
   await page.locator('#rule-when [data-rule-part=kind] option[value=button]').waitFor({state:'attached'})
   // And a lost connection is tried again.
   let lost=0;await page.route(/_rule=/,r=>lost++?r.continue():r.abort())
   await page.locator('#rule-when [data-rule-part=kind]').selectOption('button');await page.locator('#rule-when [data-rule-part=label]').waitFor()
   // While the server draws the choices again they wait, so nothing that
   // somebody types gets lost.
   await page.getByRole('button',{name:'Add step'}).click();await page.locator('#rule-step-1').waitFor()
   for(const n of [0,1])await page.locator('#rule-step-'+n+' [data-rule-part=do]').selectOption('write'),await page.locator('#rule-step-'+n+' [data-rule-part=text]').waitFor()
   await page.route(/_rule=/,async r=>{await new Promise(done=>setTimeout(done,500));await r.continue()})
   await page.locator('#rule-step-0 [data-rule-part=do]').selectOption('wait')
   await page.getByRole('button',{name:'Try it out'}).click();await page.getByText('the next choices are on their way').waitFor()
   await page.locator('#rule-step-1 [data-rule-part=text]').click();await page.keyboard.type('call him',{delay:200});await page.waitForTimeout(1200)
   if(!await page.locator('#rule-step-0 [data-rule-part=days]').count()||await page.locator('#rule-step-1 [data-rule-part=text]').inputValue()!=='call him')throw new Error('a step or what was typed is gone')
   // A new order keeps what was typed early, and has the terms of its customer.
   const slow=async early=>{
    await page.goto(site+'/app/create?resource=orders&sor_acc_fk=4',{waitUntil:'commit'});await early()
    await page.waitForFunction(()=>globalThis.hydrateLines&&document.readyState==='complete');await page.waitForTimeout(700)
    return page.locator('[name=sor_ter_fk]').inputValue()
   }
   const usual=await slow(async()=>{}),amount=page.locator('[data-line] [name$="[sol_quantity]"]')
   const terms=await slow(async()=>{await page.locator('[name=sor_name]').fill('Typed early');await amount.nth(1).fill('7')})
   if(terms!==usual)throw new Error('the terms are not those of the customer')
   if(await page.locator('[name=sor_name]').inputValue()!=='Typed early'||await amount.first().inputValue()!=='7'||await amount.count()!==1)throw new Error('what was typed early is gone')
   await page.unrouteAll({behavior:'ignoreErrors'})
  },
  async 'refuse a line with a large discount'(page){
   await page.goto(site+'/app/save_rules?new=1');await page.getByText('Watch large discounts').click()
   const part=(at,x)=>page.locator(at+' [data-rule-part="'+x+'"]'),say=word()
   await part('#rule-test-1','field').waitFor();await page.getByRole('button',{name:'Add condition'}).click()
   await part('#rule-test-2','field').selectOption('order_lines.');await part('#rule-test-2','far').selectOption('sol_quantity');await part('#rule-test-2','op').selectOption('gt')
   await page.locator('[data-rule-body]:not([inert])').waitFor();await part('#rule-test-2','values').fill('2')
   await page.locator('[data-rule-words]').getByText('Quantity is more than 2').waitFor();await page.locator('[name=say]').fill(say)
   const form=page.url();await page.getByRole('button',{name:'Save and switch on'}).click();await page.waitForURL(to=>to.href!==form,{waitUntil:'load'})
   const order=(quantity,discount)=>page.request.post(site+'/api/orders',{data:{sor_name:word(),sor_acc_fk:1,order_lines:[{sol_prd_fk:1,sol_quantity:quantity,sol_price:20,sol_discount:discount}]},headers:{...headers,'Content-Type':'application/json'}})
   const bad=await order(3,30),good=await order(1,30)
   if(bad.status()!==422||!(await bad.text()).includes(say)||!good.ok())throw new Error('the rule gave '+bad.status()+' and '+good.status())
   // The rule would be in the way of the next steps.
   await page.goto(site+'/app/save_rules');await page.getByRole('link',{name:say}).first().click()
   await page.getByRole('button',{name:'Delete',exact:true}).first().click();await page.locator('#rule-gone .danger').click();await page.waitForURL(/save_rules$/)
  },
  async 'make a button that waits before it goes on'(page){
   const name=word(),label=word().slice(0,20);await page.goto(site+'/app/automations?new=1')
   const part=(at,x)=>page.locator(at+' [data-rule-part="'+x+'"]'),body=page.locator('[data-rule-body]')
   // Each choice draws the form again. The next one waits for what it needs.
   await page.locator('[data-rule-part=of]').selectOption('orders');await part('#rule-when','kind').locator('option[value=button]').waitFor({state:'attached'})
   await part('#rule-when','kind').selectOption('button');await part('#rule-when','label').fill(label);await page.getByLabel('Administrator',{exact:true}).check()
   await body.getByRole('button',{name:'Add condition'}).click();await part('#rule-test-0','field').selectOption('sor_acc_fk.')
   await part('#rule-test-0','far').selectOption('acc_city');await part('#rule-test-0','op').selectOption('present')
   await part('#rule-step-0','do').selectOption('write');await part('#rule-step-0','text').fill('A first look')
   await body.getByRole('button',{name:'Add step'}).click();await part('#rule-step-1','do').selectOption('wait')
   await part('#rule-step-1','field').selectOption('sor_due');await part('#rule-step-1','side').selectOption('before');await part('#rule-step-1','days').fill('2')
   await page.locator('[data-rule-words]').getByText('wait until 2 days before Promised for').waitFor()
   await part('#rule-step-1','field').selectOption('');await part('#rule-step-1','time').fill('09:00')
   await part('#rule-step-1','unit').selectOption('hours');await part('#rule-step-1','time').waitFor({state:'detached'});await part('#rule-step-1','days').fill('3')
   await body.getByRole('button',{name:'Add step'}).click();await part('#rule-step-2','do').selectOption('write');await part('#rule-step-2','text').fill('A second look')
   await page.locator('[data-rule-words]').getByText('then wait 3 hours, then write').waitFor()
   await page.locator('[name=name]').fill(name)
   const form=page.url(),answer=page.waitForResponse(r=>r.url().endsWith('/api/automations')&&r.request().method()==='POST')
   await page.getByRole('button',{name:'Save and switch on'}).click();if(!(await answer).ok())throw new Error(await (await answer).text())
   await page.waitForURL(to=>to.href!==form,{waitUntil:'load'})
   const order=(await rows('/app/orders'))[0].sor_id
   await page.goto(site+'/app/orders/'+order)
   // Leaving the page before the answer would drop the request.
   const pressed=page.waitForResponse(r=>r.url().endsWith('/api/automations/press'));await page.getByRole('button',{name:label}).click()
   if(!(await pressed).ok())throw new Error(await (await pressed).text())
   // The order says what waits for it.
   for(let n=0;n<20&&!await page.getByRole('button',{name:'planned'}).count();n++){await page.waitForTimeout(500);await page.reload()}
   await page.getByRole('button',{name:'planned'}).click();await page.locator('.planlist').getByText(name).waitFor()
   await page.goto(site+'/app/automations');await page.getByRole('link',{name}).click()
   for(let n=0;n<20&&!await page.getByRole('button',{name:'Go on now'}).count();n++){await page.waitForTimeout(500);await page.reload()}
   await page.getByRole('button',{name:'Go on now'}).click();await page.locator('.runlist').getByText('Done').waitFor()
   if(await page.locator('.runlist small').getByText('Wrote a message').count()!==2)throw new Error('it did not go on with the second message')
  },
 }
 const rows=async path=>{const list=await read(path+'?limit=500');return Array.isArray(list)?list:Object.values(list)[0]}
 const hours=async()=>({sum:(await rows('/app/time')).reduce((n,x)=>n+x.tim_hours,0)})
 return Object.entries(all).map(([name,run])=>({name:'step '+name,run}))
}
