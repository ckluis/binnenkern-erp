// What a form needs beside a plain value in each required field: by the name of
// the record or of the action. A name of a line is that of its first line.
const word=()=>'t'+Math.random().toString(36).replace(/\d/g,'').slice(2,7).padEnd(5,'x')
const day=n=>{const d=new Date();d.setUTCDate(d.getUTCDate()+n);return d.toISOString().slice(0,10)}
// The first Monday after so many days, as some things need a working day.
const monday=n=>{const d=new Date();d.setUTCDate(d.getUTCDate()+n);while(d.getUTCDay()!==1)d.setUTCDate(d.getUTCDate()+1);return d.toISOString().slice(0,10)}
export {word,day,monday}
export const values={
 // New records.
 time:()=>({tim_prj_fk:undefined}),
 leave:()=>({lea_from:monday(-130),lea_until:monday(-130)}),
 leave_rights:()=>({lvr_from:day(800),lvr_until:day(1000)}),
 expense_claims:()=>({'expense_lines[0][exl_exk_fk]':undefined,'expense_lines[0][exl_name]':'Lunch','expense_lines[0][exl_amount]':12}),
 pay_components:()=>({pac_code:word()}),
 salaries:()=>({sal_hours:40,sal_from:day(500)}),
 // The form proposes last year, and a step before it can have made that one.
 pay_years:()=>({pye_from:'2015-01-01',pye_until:'2015-12-31'}),
 equipment:()=>({eqp_name:'Test rack'}),
 service_levels:()=>({'service_targets[0][svt_answer]':4}),
 check_plans:()=>({'check_plan_lines[0][cpi_name]':'No scratches'}),
 products:()=>({prd_code:word().toUpperCase()}),
 families:()=>({fam_code:word().toUpperCase()}),
 options:()=>({'option_values[0][opv_name]':'Red','option_values[0][opv_code]':'RED'}),
 loans:()=>({lon_amount:600}),
 coupons:()=>({cpn_code:word()}),
 prices:()=>({prc_price:12}),
 bills:()=>({'bill_lines[0][bll_price]':5}),
 recurring_bills:()=>({'recurring_bill_lines[0][rbn_price]':5}),
 landed_costs:()=>({lco_amount:25}),
 boms:()=>({bom_prd_made_fk:'Pallet racking bay','bom_lines[0][bml_prd_fk]':'Mounting bracket','bom_operations[0][bmo_wks_fk]':undefined}),
 transfers:()=>({trf_whs_from_fk:undefined,trf_whs_to_fk:'Reno depot'}),
 banks:()=>({bnk_lac_fk:'Cash in the safe'}),
 postings:()=>({'posting_lines[0][jln_lac_fk]':undefined,'posting_lines[0][jln_debit]':5,'posting_lines[1][jln_lac_fk]':undefined,'posting_lines[1][jln_credit]':5}),
 tax_returns:()=>({txr_until:'2023-12-31'}),
 budgets:()=>({'budget_lines[0][bdl_amount]':100}),
 booking_pages:()=>({bkp_word:word()}),
 // Actions.
 finish_interview:()=>({itv_score:4}),
 make_product:()=>({wor_quantity:2}),
 add_freight:()=>({lco_amount:10}),
 correct_clocking:()=>({clk_from:'09:00',clk_to:'12:00'}),
 log_issue_time:()=>({tim_date:day(0)}),
}
