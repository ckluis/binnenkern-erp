# Binnenkern ERP

An ERP built on [Binnenkern](https://github.com/ckluis/binnenkern), a Go framework for business applications.

The goal is to push the framework. Each ERP feature tests its HTML and design capabilities as well as its engine. When the ERP needs something the framework lacks, the framework gets it, on the way to a framework for SaaS products.

**Early preview** · [Website](https://ckluis.github.io/binnenkern-erp/) · [MIT](LICENSE) · Fictional data only

## Run it

Use Go 1.25 or later. Clone both repositories side by side, because the ERP builds against the framework source next to it.

```sh
git clone https://github.com/ckluis/binnenkern
git clone https://github.com/ckluis/binnenkern-erp
cd binnenkern-erp
go tool binnenkern dev -app app -port 8183
```

Open [the home page](http://127.0.0.1:8183/app/home). The local demo gives every caller editor access, so keep it on loopback.

## What works today

- **Home and inbox:** each role starts with its own figures and the records that wait for it: an order to release, a purchase to approve, a bill that is due. Do the work from the list, mark an item as read or put it off until a day. It leaves the inbox when the work is done.
- **English and Dutch:** each person chooses a language in the menu beside their name, and the company has one for everybody else. A customer or supplier can have their own. Their quotations, invoices, emails and portal are in it, whoever sends them. A missing text shows in English.
- **Languages and texts:** an administrator adds one of 23 languages, sees what is missing, and translates or corrects it on the page. People read the change at once. Fields, lists and forms of your own can have a name in each language, and English words can be replaced by the ones your company uses. Give a file to a translator as CSV or JSON and bring it back in.
- **Commands and keys:** press Command K or Ctrl K to run an action on the open record, start a new one or find *INV-9*. J and K move through any list, Enter opens a row, X ticks it, and `?` shows the rest. Type the name of a customer or supplier to find their latest documents.
- **Leads:** note who asked, what they need and when to follow up. Log a contact, qualify the lead and turn it into a deal. The app makes the account and the contact with it, or uses the ones you have, and warns when you may know the company already. A dropped lead keeps its reason.
- **CRM:** accounts, contacts, a deal pipeline, tasks and customer success. A deal is lost only with a reason. *Wins & losses* shows the reasons, the competitors and which sources bring in deals.
- **Forecast and targets:** see what is won this month, quarter or year next to the target, what is sure and what may come on top, by person, team, territory and campaign. Everybody judges their own deals, on the deal or in the forecast, and says what they expect themselves. Administrators set the targets on one page. A team lead sees the people of the team, and the page shows what changed in the last days.
- **Territories:** divide customers and leads by country, region, city, industry and segment. Each finds its territory at once, also after you change the rules, and the closest rule wins. Choose one by hand and that stays. Give selected customers or leads to whoever looks after their territory.
- **Campaigns:** plan a campaign with a budget and a number of leads you want, put leads and contacts on its list and note who answered or took part. It counts the leads and deals that came from it, what they are worth and what each lead cost.
- **Duplicates:** the app lists customers and contacts that look the same. Put two next to each other, choose what to keep, and everything of the other one moves over. Old links lead to the one that stays.
- **Changing companies:** a contact who leaves for another customer moves there in one step. You see first which open deals and issues can go along, choose the ones that do, and read why another one has to stay.
- **Discussions:** talk about any record on the record itself. Mention a colleague and it reaches their inbox. Mention a record and it shows where it was named. Only people who can open the record can read along.
- **Channels and messages:** talk in open and private channels, or directly with up to eight people. Messages arrive at once, and you see who is there and who is writing. Answer below a message, put a sign on it, pin it for everybody, or mute a channel. Files go along with a message, also when you drop or paste them, and each channel lists what was sent there.
- **Records in a chat:** share an order, a purchase or a task with one click, or type # and its number. Everybody sees of it what their role allows. Whoever may approve a purchase does it right there, and the card changes for the others.
- **Assistant:** ask about your records in your own words, and approve each change before it happens. It sees what you may see, keeps to a monthly budget, and nobody else reads your conversations. An administrator connects it on the Assistant page with a key of your own from Anthropic, OpenAI, Google or OpenRouter, and chooses the model. To try it without a key, start the app with `BINNENKERN_ASSISTANT=practice`: this practice model knows simple questions, costs nothing and sends nothing anywhere.
- **Calls:** talk with sound, cameras and a shared screen, up to sixteen people, from a channel, a direct message or a meeting. The others see at once that a call goes on, and join with one click. Your own server passes everything on. A call is only recorded when everybody in it agrees, guests included, and the recording is deleted after 30 days. Start the app with `BINNENKERN_CALLS=3478` and open that port for UDP and TCP. Behind a router, also set `BINNENKERN_CALLS_ADDRESS` to the public address. Colleagues need an address with `https`. Tick Video call in a meeting or on a booking page, and guests from outside get a link of their own in the invitation, without an account. They wait until one of you is there. For networks that let only websites through, the [guide](https://github.com/ckluis/binnenkern/blob/main/docs/GUIDE.md#calls-on-networks-that-allow-only-websites) shows how to offer a second way at port 443.
- **Canvases:** draw together with notes, shapes, frames, lines and pictures, on a computer or a phone. Put a customer, an order or a task on the board, and its card shows the state as it is now, to people who may see it. Turn a note into a task. Start from a template, and keep a canvas in a folder or on a customer or project.
- **Documents:** write together in one text, with headings, checklists, tables, pictures, colleagues and records in it. Several people fill in one table at once, and cells from a spreadsheet paste straight in. Comment on a sentence, start from a template, and compare or take back an older version. Save it as PDF or Markdown, and bring in Markdown, text or CSV files. Keep a document in a folder, in a private one, or on an account or an order, where only people who can open that record read it.
- **Knowledge base:** support writes articles and publishes them when they are ready. Readers keep the published text while you change it, and say whether it helped. An issue shows the articles that fit and puts one in your answer.
- **Mailboxes:** everybody has one, and a team can share one. Answer, mark as done, or put an email off until it comes back. Take a conversation so that nobody else answers it too, and put it with a deal or an order. Only the people in a mailbox read it. The page of a customer shows as much as you choose.
- **Calendar:** see your day, week or month, and up to eight colleagues side by side. Draw a meeting, drag it to another time and take it back. Find a time in which everybody works and is free. Guests get an invitation by email, and their answer comes back to the meeting. A private meeting shows others only that you are busy. A booking page lets people outside choose a free time, which counts once they confirm it by email.
- **Meetings with customers:** plan one from an account, a contact, a deal, a lead or a project, and see the next and past ones there. Give people an address where they choose a free time themselves.
- **Search:** find words in records, documents, articles, messages and your own emails, as far as you may read them.
- **One field to choose or add:** type part of a name to find a customer, supplier or product. If it is not there, add it from the same field and go on with your document.
- **Nothing lost:** a button on a page with unsaved changes saves them first and says so. Errors name the field and what is wrong with it.
- **Help:** ask *how do I receive goods* and get the steps with a link to the right page. Each role reads only about its own work.
- **Files:** drop a signed quotation, a photo of a delivery or a scanned bill on its record. Everyone who can open the record can open the file.
- **Email:** send a quotation, an order confirmation, an invoice, a reminder, a statement or a purchase order from its page, with the PDF attached. The text comes from a template, and you see the result while you write. You can take an email back for ten seconds, and one that fails shows up in your inbox. Set up a [mail server](https://github.com/ckluis/binnenkern/blob/main/docs/GUIDE.md#send-emails-about-a-record) first. Without one nothing leaves, and you can open the email in your own mail program. To [receive email](https://github.com/ckluis/binnenkern/blob/main/docs/GUIDE.md#take-in-email), let your mail server hand it to the app. Tick several invoices or reminders to email each customer their own.
- **Quotations:** write an offer for a customer or a deal, print it and mark it as sent. It expires after its last day. When the customer accepts, the app drafts the sales order with the same lines and wins the deal at that amount. A declined or expired quotation can be revised.
- **Sizes and colors:** a family, such as a work jacket, holds what its variants share and shows them in a grid of size by color with the stock of each. Tick the combinations you sell and each becomes a product with its own code, barcode and stock. On an order or a purchase, fill in quantities in the same grid. One price can cover the whole family, and at the till a family is one tile.
- **Boxes and pieces:** give a product other units, such as a box of 12 or a reel of 100 metres, each with its own barcode and price. Choose one on any line, from quotation to credit note and from purchase to return, on transfers, bills of materials and at the till. Stock, reservations and planning keep counting pieces. Restocking asks for whole boxes, and scanning a box adds the box.
- **Price lists:** give a customer or a group of customers their own prices or discounts, for a product, a product group or everything, from a quantity on and between two days. Quotations, orders, invoices and the till look up the price. Type another one and the usual price stays beside it. Try a price on the list, or import the whole list from CSV.
- **Promotions:** three for two, a bracket with every gateway, or a week with 10% off, with dates, a least amount and a customer group. They count by themselves in quotations, orders, the customer portal and the till, each if you want it to. The one that saves the customer most goes first, a discount you type stays, and each promotion shows what was sold with it.
- **Order to cash:** a won deal without a quotation drafts a sales order too. Its lines take price, tax and income account from the product, and totals update as you type. You can deliver all of an order or part of it. Each delivery creates its own invoice and journal entry, and payments can be partial.
- **Lists in groups:** group any list by a choice, a person, a customer or the month of a date, with a total per group. Sort by several columns, and find a field in the Filter and Columns menus by typing. Join two filters with "or" to see records that fit one of them. Drag the edge of a column to make it wider or narrower, and your browser keeps that.
- **Lists as a calendar:** see orders, invoices, bills, tasks, projects, leave and every other list with a day as a month. Projects and leave run from their first to their last day, and you can drag a task or a project to another day.
- **Reports:** choose records, filters, groups, numbers and a period, and see the chart and the table change at once. Compare with an earlier period, save the report and share it with a role. Everybody who opens it sees only what their role allows. A number can be worked out from others, such as a margin as a percentage or the cost of a lead, and the total is worked out again and not added up. 34 reports are ready, such as open deals by stage, margin by product and what customers still owe.
- **Reports by email:** send a report or a dashboard every day, every working day, every week or every month, to people or to everybody with a role. Each receiver gets the numbers that their own role shows, and can stop it. The numbers can come along as a CSV file.
- **Dashboards:** put reports next to each other, drag them to their place and make them wider. Each role starts with a dashboard for its own work, and one period can apply to all reports on it.
- **How long work takes:** see the usual and the longest time from request to finish and from start to finish, per week and per team.
- **Editing in a list:** change a value in its cell and go from cell to cell with the arrow keys. When a colleague changed something else on the record, both changes stand. When they changed the same value, you see theirs and choose.
- **Short forms:** a new deal, lead, customer, contact, task, product, supplier or issue starts with the few fields that count. The rest is one click away.
- **Light and dark:** every page follows the device, or the choice at the bottom of the menu.
- **No dead ends:** a wrong address, a removed record or a page your role has not got says what happened and where to go on. A record without a page for your role shows what you may read of it.
- **Your own fields:** an administrator adds a text, number, amount, date, choice, link or calculation to 18 kinds of records, from accounts to work orders, and to the lines of quotations, orders, deliveries, invoices, purchases and bills. The field is in the form, on the record, in lists, filters, exports and imports, and on paper if you ask for it. Make it needed, always or only when another field says so, let it differ for every record, or let one choice decide which others are left. Limit who sees or changes it, and archive it without losing what people filled in.
- **Your own lists:** an administrator adds a list for what the app has no page for, such as vehicles or service contracts. It has its own page, records, search, filters, groups, import and export, shows as a table, a board or a calendar, and it links to customers, orders and colleagues in both directions. You choose per role who reads it, who changes it and who sees only their own.
- **Your own forms:** put the fields of a form in the order you work in, under your own headings, and hide what a role does not need. A preview shows the form while you move things. Every change is a version you can go back to.
- **Returns and credit notes:** credit an invoice in full or line by line, whether it is open or paid. The credit first lowers the balance. What the customer had already paid becomes a refund to send. Goods that can be sold again go back into stock at the cost they left with, and one journal entry reverses the sale.
- **Getting paid:** see what each customer owes and how late it is, next to what you owe each supplier. One payment can cover several invoices or bills. It starts with the oldest, and you can change what each one gets. A statement shows every invoice, payment and credit with the balance after it, on screen and on paper. Every Monday the app looks for late customers who heard nothing for two weeks and puts them in your inbox. Nothing is written or sent until you choose *Remind*. The wording gets firmer with the second and third letter.
- **Credit limits:** set how much a customer may owe, counting open invoices and booked orders less deposits and credits. An order over the limit waits, and the hold ends when they pay. Finance can allow one order with a reason, and see all orders that wait.
- **Payment terms:** give a customer or a supplier terms such as *Net 30*, *half now and half in 30 days* or three instalments. Quotations and orders copy them, and each invoice shows its own due dates. A payment covers the earliest instalment first. Aging, statements and reminders look at each instalment.
- **Bills without a purchase:** enter rent, phone or repairs with a line per expense account. Post the draft when it is right, or repeat an earlier bill next month. You can start one from a line on your bank statement.
- **Invoices without an order:** charge for training or a licence without a sales order. Write a draft, post it, and it gets the same due dates, tax and journal entry as any other. Goods still leave with a delivery.
- **Recurring bills and invoices:** agree on the lines, the rhythm and the first day. The app makes each document on its day, as a draft or already posted, and shows the next six dates. Pause it, end it or make the next one early. A month without a 31st uses its last day.
- **Automations:** an administrator lets work do itself, without a developer. Choose what starts it, when it counts and what happens: fill in fields, give work to people in turn, run an action, add a record, write a message, send the customer an email with the document, or call another service such as a chat program. A step can choose between branches: if this, otherwise that. Eleven examples help to begin, such as urgent work that skips triage or a reminder before a due date. You can try one out before it runs, read what each one did, and find what failed in the inbox.
- **Schedules:** see what runs by itself, when it runs next and what it did. Pause it or run it now. What was missed while the server was off is made up for, and what could not be done waits in the inbox with the reason.
- **Projects:** start one from a won deal or an order, or on its own. Plan its tasks in a list, on a board or on a timeline, where a task that runs late moves the ones behind it. See the hours, the costs and the margin against the plan while the work goes on.
- **Teams and their work:** each team names its own steps and works from a list or a board. Tasks have labels, estimates, sub-tasks and relations such as *blocked by*. Find the other task by typing part of its title. Press S, A, P or L to change the step, the person, the priority or the labels of one task or of all ticked ones, and undo it from the message. Drag tasks between groups on a list or a board.
- **Triage:** work from outside the team waits until somebody accepts it, keeps it for later or declines it. Whoever asked can follow it, also when support reports a mistake from an issue. Everybody can work in a team, whatever their role, and only its members decide what it takes on. A private team stays with its members.
- **Cycles:** plan in periods of one or more weeks that appear by themselves. A chart compares what is finished with an even pace. When a cycle ends, open tasks move to the next one and the totals stay.
- **Roadmap:** see projects per initiative on one timeline with their milestones. A short update with a health of *On track*, *At risk* or *Off track* tells everyone how a project stands. A project that nobody wrote about for two weeks waits in the inbox of its lead.
- **Timesheets:** write a week of hours in one sheet, copy the lines of last week, or log time from a task. Each hour takes its price and its cost from the project and the kind of work.
- **Billing a project:** draft an invoice for the hours up to a day, purchases to pass on with a markup, and finished tasks with a fixed amount. Each is billed once, and cancelling the draft gives them back. The app can draft it every month. A project from an order leaves the billing to the order.
- **Support:** an email from a customer opens an issue, and every answer joins the same conversation. Take it, answer from a template on the page and write down what solved it. Work from a list or a board, close one that another issue covers, and see how the same product was fixed before.
- **Customer portal:** invite a contact, and they see the quotations, orders, deliveries, invoices, credit notes and statement of their own company on a phone or a computer, and download them as PDF. They accept or decline a quotation with their order number, ask about a document, and open and answer issues with files. Drafts, costs and notes of colleagues stay inside.
- **Orders from customers:** tick *Customers can order it* on a product, and customers order it in the portal at their own prices, or repeat an earlier order. It arrives as a draft in *Orders to book*. Booking it, the credit limit and approvals work as for every other order, and the customer can withdraw it until you book it.
- **Help for customers:** a published article marked *For customers* shows in the portal, and comes up while somebody writes a new issue. Drafts and articles for colleagues stay inside.
- **Forms for your website:** link to a page where a visitor asks for a call, which becomes a lead, or for help, which becomes an issue. No sign-in. A flood of messages is slowed down, and the form stays open for everybody else.
- **Service levels:** promise a first answer and a solution by priority. The clocks count your opening hours, skip your closed days and stand still while you wait for the customer. An issue that runs late is escalated by itself. *Response times* shows how often you keep the promise, by priority, kind, colleague, customer and product. An answer that you take back, or that never goes out, starts the clock again.
- **Equipment:** keep what each customer has, with its serial number, warranty and service agreement. Delivering a product with a warranty adds it to the list. Planned maintenance opens an issue on its day.
- **Support hours:** log time on an issue or in the timesheet. Bill it, or leave it free of charge.
- **Tasks on any record:** add a task to an issue, an order, a customer or a product. It shows on the record and in the inbox of whoever does it.
- **Bank:** import a statement as CSV and match it with the books. Each line shows what it probably is and why. Accept the sure matches together, record a missing payment or book a fee or a transfer from the line itself. Every bank account shows how the books and the bank agree, and prints that per month.
- **Deposits:** money without an invoice, or more than was due, stays as a deposit. Use it on a later invoice or bill, or record a refund.
- **Importing files:** bring in bank statements, suppliers, products, accounts and contacts from CSV. You see what happens to every row first, rows that are there already are left out, and you can undo an import until its rows are used.
- **Purchase to payment:** the server records who requested a purchase, and a different employee has to approve it. Goods can arrive in parts, and each receipt creates a supplier bill and a journal entry. Enter the number and the amounts of the supplier's invoice when it comes. If they differ from what you received, the difference is booked and the bill follows their invoice.
- **Requests for quotation:** ask several suppliers for the same items, and print or email each request. Compare their prices, other costs, delivery and terms side by side, then order all of it from one or split it. The purchase copies the prices.
- **Approval limits:** set how much each role or person may approve for purchases and expenses. A purchase or claim shows who is next, and a refusal says what your limit is.
- **Budgets:** set an amount per account and period, for a department, a project or the whole company. A purchase, bill or expense claim shows what it does to the budget before anyone approves it. Each budget warns, or refuses what goes over. Copy one to the next year.
- **Freight and duty:** spread the bill of the carrier or customs over the goods it belongs to, by value, quantity or weight. Goods that are still in stock become worth more, and the part for goods that are gone is a cost at once.
- **Using a credit:** what is left on a credit note or a supplier return can pay another open invoice or bill of the same party. The screen lists only the documents that fit and uses as much as fits. Receivables and payables stay equal to the open documents.
- **Tax codes and returns:** each line has a tax code, taken from the product or the customer. A tax return adds up sales and purchases per code through the last day of a period, lists the entries behind them, and moves the total to *Tax to pay* when you file it. An entry added later goes on the next return.
- **Tax on purchases:** each line has its own code. Set *Reclaim tax* on a supplier when you get the tax back, and it goes to its own account. Otherwise the tax is part of the cost, in stock as well as in expenses.
- **Combined tax and reverse charge:** a tax code can be made up of others, such as one for the state and one for the city. Each gets its own amount in the ledger and on the return, to the cent. When a supplier abroad charges no tax, give them a code for tax that you declare yourself. You pay them without it, and it appears on your return.
- **Returns to a supplier:** credit a receipt in full or line by line, and choose how many units leave the shelf. The credit first lowers the bill. What you had already paid becomes a refund to receive. Goods leave stock at their average cost, and any difference with the credit goes to Stock adjustments.
- **Inventory:** quantity on hand, moving average cost and stock value for each stocked product, with the movements behind them. A delivery posts its cost of sales, a count corrects the stock, and nothing can be delivered that is not there.
- **Warehouses:** see each product per warehouse, today or at the end of any day. Orders and purchases name the warehouse they use. A transfer moves goods, which count as in transit until they arrive.
- **Reserving stock:** keep free units for an order, so that no other order can take them. A delivery starts with what is reserved, and cancelling or closing the order frees the rest.
- **Picking and packing:** press *Pick* on an order, or on several, for a list of what is in stock, in the order of your shelves. Count on a phone by touch or scan products, boxes, batches and serial numbers. *One walk* adds up all your lists. What you cannot find stays on the order. Pack the goods in boxes or on pallets, print a label for each, and ship: the delivery and the invoice take what was picked. Orders also ship without a list.
- **Reordering:** set a level, an order size and a supplier per product. The app compares the level with stock, open orders and goods on the way, and drafts one purchase per supplier for what falls short.
- **Bills of materials:** list the parts, the waste and the work a product takes. A part can have its own bill, and you see every level as one tree with its cost and what is short. A new version is a draft until you activate it, and orders under way keep the version they started with.
- **Work orders:** plan one from a sales order, from a shortage or on its own. Reserve its materials, issue them, start and stop the clock on each operation, and finish all or part of it. Plan on a board or a timeline, and print the order for the workshop. Only units that passed every operation can go into stock. Take finished units back when you counted wrong, also after an inspection or with the draft bill of a supplier, and stock and cost are as they were before. Bring back what was scrapped by mistake, and correct hours until the order is finished. A clock that ran for more than ten hours asks how long you really worked.
- **What it really cost:** materials and hours collect in work in progress, and finished units go into stock at that cost. Rejected units and leftovers take their share. You can return unused materials, close an order early or take a product apart, and each step writes its journal entry.
- **Planning:** see what to make and what to buy, by when and why, for all open orders and every level of parts. Turn a row into a work order or a purchase request.
- **Capacity:** see how full each workstation is per day, counting its opening hours, and when each order will be done. *Production figures* compares output, hours and cost with the plan.
- **Shop floor:** people in the workshop get one page with the work they can do now, large buttons for a phone, and no costs.
- **Batches and serial numbers:** follow a product by batch or by serial number, with an expiry date. Choose, type or scan the numbers when goods arrive, leave, move, come back, are counted or go into work. The batch that expires first is suggested. Each number shows its way from the supplier to the customer, what it was made from and what it went into.
- **Recalls:** block a batch, or recall it and get a letter for every customer who still has units. Email or print the letters and note the answers. A serial number stays with the customer's equipment, so support sees it on an issue.
- **Quality:** give a product a checklist with measured limits and yes or no checks, for receipt, after production or before delivery. Goods stay on hold until somebody accepts them. Rejected units are used anyway or scrapped with a journal entry, and each rejection opens a problem with a cause, a fix and an owner. *Quality figures* compares suppliers and products.
- **Work done by a supplier:** send your materials to a supplier, see what is there, and receive the result at the cost of the materials and the work. The bill for the work waits as a draft.
- **Scanning and labels:** find a product, a number or a document by its code, with the camera of a phone or a hand scanner. Print labels with a bar code.
- **Stock movements:** one list of every unit in or out, with its warehouse, value and source. Filter it by product, warehouse or date.
- **Assets:** keep a register of what the company owns, with its place, who has it, serial number, warranty and files. A bill or a goods receipt drafts the asset, or enter one that you already use. Depreciation follows a straight line, a declining balance or your own amounts, and each asset shows its whole plan.
- **Depreciation and value:** each month is booked on its last day with its journal entry, and part of a month counts by its days. Change the value or the time it lasts, split off one laptop out of four, or sell or scrap it. You see the gain or loss before you confirm.
- **Asset register:** cost, depreciation and value at the end of any month, quarter or year, per asset or per category, checked against the ledger.
- **Who has what:** hand an asset to a colleague or move it to another place. The history stays, and you can print a receipt to sign and a label to scan.
- **Repairs and maintenance:** report a fault, take the job, use parts from stock and note the bill. The cost is an expense or adds to the value. A maintenance plan opens the next job on its day.
- **Costs over months:** spread a yearly insurance bill or a prepaid subscription over the months it covers. Each month gets its part in the profit and loss statement.
- **Employees:** keep the department, manager, contract and dates of each person, with a personal file that only they and personnel see. A checklist for joining or leaving gives every task to somebody. Nobody can leave while they still hold a laptop.
- **Hiring:** write a job opening, choose who is in the hiring team, and put it on your website. People apply there with their CV. Move applicants along on a board, plan interviews that each interviewer judges alone, before reading what the others gave, and send an offer as a letter. One click makes the applicant an employee with their pay and first steps. A confidential job stays within its team.
- **Applicants' data:** only personnel and the hiring team see it. Some months after the end it is deleted by itself, with files, emails, meetings and documents, and the name leaves every other text, or at once when somebody asks.
- **My page:** everyone finds their own leave, hours, expenses, payslips and assets in one place, and changes their own address.
- **Leave:** set the days per person and year. They can build up each month and carry over with a last day. A request counts working days without public holidays, shows what is left, and goes to the manager. A calendar shows who is away without the reason.
- **Timesheets:** hand in a week, and the manager approves it or sends it back. A reminder goes to people with missing hours. Only approved hours go on an invoice or a payslip, and a project shows how much still waits. A cost and a price per person count for the projects from a day.
- **Clock:** people who use it clock in and out, also on a phone, and those hours go to the manager for approval. A time that was forgotten is corrected with a reason, which the manager sees. Only the time is kept, no place and no picture.
- **Shifts:** the lead of a team plans the week, copies it to the next ones, and publishes it at once. Nobody is planned twice or during their leave, and too little rest is marked. Members take open shifts and swap with each other, with or without the approval of the lead.
- **Appraisals and goals:** the employee and the manager answer the same questions, and read each other's answers once both are done. They write down what they agreed, the employee replies and confirms, and the goals stay in view all year. Only they, the managers above, personnel and administrators see it.
- **Training and certificates:** plan sessions of a course, invite people one by one or a whole team, and write down who passed. People can also sign up themselves, with approval of their manager where the course asks for it. When a session is full there is a waiting list, and whoever waits longest gets the next place. Passing gives the certificate of the course. The person and personnel hear about a certificate before it ends, until there is a newer one. A kind of shift or a workstation can ask for a certificate, so nobody is planned or logs work there without a valid one. Results are read by the person, their managers, whoever looks after the session and personnel.
- **Clock at the door:** put one tablet at the entrance where several people clock in and out. Personnel set it up with a link that works once, and everybody has a code of their own. The tablet shows names and never the times of others, and it cannot open Fieldwork.
- **Extra pay:** write your own rules for nights, weekends, public holidays, long days and overtime. They look at the hours on the clock, and an approved week goes to the payslip with them. Overtime next to a monthly salary is paid as well. Try a rule first, and see on each payslip where the extra comes from. The rules in the example company are examples, not law.
- **Expenses:** claim costs with receipts, or a distance by own car. The manager approves, finance books and pays. An advance covers a claim, and what is left comes back.
- **Payroll:** a salary or a pay per hour from a day, a pay run per month, and payslips to print or email. People who are paid by the hour get their approved weeks, each of them once. You write the rules for deductions and employer costs yourself and try them first. Finance gets the totals and the journal entry, but no names.
- **Till:** open a till with its change money, then scan, type or touch products on a desktop, a tablet or a phone. The total is always in view. Give a discount within the limit of the till, take cash and card for the same sale, and see the change. Park a sale and go on with the next one. A serial number sells exactly that unit. A product with a serial number asks for it before the payment opens.
- **Receipts and returns:** print a receipt on a roll of 80 or 58 mm, or email it. Scan it when goods come back, choose what can be sold again and give the money back the way it was paid.
- **Closing the till:** put cash in, bring it to the safe or pay a small purchase, each with its journal entry. Count the drawer at the end, by notes and coins if you like, and see the difference. *Till figures* compares tills, cashiers, ways to pay and products for a day or a month.
- **Accounting:** a chart of accounts, journal entries with any number of lines that must balance, reversals, account statements and a trial balance.
- **Financial statements:** a profit and loss statement and a balance sheet for any month, quarter or year, next to the period before. Every amount opens the entries behind it.
- **Sales figures:** sales, units, cost and margin by customer, product, product group, customer group or account owner, next to the period before or a year earlier. Open one line to look inside it, or download the table. *Spending* does the same for suppliers, accounts, departments and projects.
- **Expected cash:** the balance per week or month from open invoices, orders, bills, purchases, recurring documents, wages and tax. See what happens when customers pay late, and add plans of your own.
- **Other currencies:** give a customer, a supplier or a bank account its own currency. Quotations, orders, invoices, purchases, bills and payments use it, and prices in dollars change at the rate of the day. Each document also shows what it is worth in the books. A payment books the gain or loss, and at the end of a month one step values what is still open. Reports add everything up in dollars, and customers get their statement in their own currency.
- **Several companies:** add another company on the *Company* page. It keeps its own ledger, stock, bank accounts, closed months and numbers from 1, prints its own address, and shares your customers, suppliers, products and chart of accounts. Switch above the menu. Decide on the page of a person which companies they work in, and see the profit and loss and the balance sheet of all of them side by side.
- **Books in another currency:** choose euros, pounds or another currency when you add a company. Its prices, costs and limits start converted at the rate you give, and every screen, print and report there is in that currency. Rates you enter in the first company arrive there too. Side by side, the figures of all companies are in one currency: balances at the rate of the last day, results at the average of each month, and the difference on a line of its own.
- **Sales between your companies:** an order for one of your companies writes the purchase there, and the other way around. Goods that leave show up as a receipt on the way, their invoice becomes the bill, and a payment, a return, a credit note or a cancellation follows on the other side. When the other company has closed the month, or does not agree, it waits under *Between companies* with the reason, and somebody there takes it in or declines. The figures of all companies together leave these sales out, with the profit on goods that are still in stock, and a table shows whether both agree on what they owe each other.
- **Closing a period:** finance closes a month after a short checklist. Nothing can then be posted on those days, by a person, an action or the API. An administrator can reopen the latest one.
- **Documents on paper:** print quotations, order confirmations, delivery notes, invoices, credit notes, purchase orders, customer statements and payment reminders, or save them as PDF. Tick several in a list to print them in one go. The *Company* page holds your address, tax number and payment details.
- **Lists for daily work:** filter any list by any field, choose and order its columns, and save the result for yourself or the team. Tick several rows to approve, release, deliver, receive or settle them together, and download what you see as CSV. Each role gets only its own rows, fields and actions.
- **Roles:** sales, account managers, sales team leads, the board, fulfillment, finance, buyers, production, operators, support, personnel, cashiers, store managers, project managers and the team work in the same screens, each limited to their own pages, records and actions. Sales works on leads and deals and writes quotations, fulfillment writes orders, buyers write purchases and suppliers, finance writes journal entries, and project managers plan the work and draft its invoices. Support works on issues and equipment, sets the service levels and never sees a cost. The team sees its projects and tasks and writes hours, without any amounts. Production plans and releases work, and operators book their materials and hours without seeing what anything costs. Personnel looks after employees, leave and pay, and everyone else sees only their own pay. Fulfillment and buyers can return goods, and finance records the refund. A cashier sees their own sessions and no costs, and a store manager sees every till. A buyer cannot approve a purchase they requested.
- **Edit where you read:** change the stage, amount or owner of a deal in the list or on its page, without a form. Enter saves, Tab goes to the next field and Escape stops. Tick several rows to give them all the same value. *Undo* or Command Z takes it back, step by step. The same works for accounts, contacts, tasks, leads, issues, products and other records.
- **Who changed what:** each record lists every change with the person, the time, and the old and new value. A role sees only the fields it may see, and private values stay out.
- **People and sign-in:** invite a colleague with a link, and they choose their own password. Change a role, stop somebody or sign them out everywhere, and see who did what in a log. Sign in with a passkey, or ask a role such as Administrator for one after the password. Programs get a key with an end date. Or let everybody sign in with the account they have at your company, and close the passwords.

## Sign in

The demo is open to everyone on your computer. To close it, open *People & sign-in* in the sidebar, invite yourself as administrator and choose a password with the link. Then invite the others. On a server, set `BINNENKERN_ACCOUNTS=on` so the app never starts open. The guide of the framework [says how it works](https://github.com/ckluis/binnenkern/blob/main/docs/GUIDE.md#people-who-sign-in-with-a-password).

To offer the ERP to other companies, let them [sign up by themselves](https://github.com/ckluis/binnenkern/blob/main/docs/GUIDE.md#let-companies-sign-up). Each gets a workspace with its own database, which starts with a ledger, tax codes, calendars and email templates instead of the example. It keeps its books in US dollars. This is off until you turn it on.

To try many roles quickly, use a file with logins instead. Save this as `identities.json` outside the project, with your own secrets. Each `user` is an id from the app's users.

```json
[
  {"login": "alex", "user": 1, "role": "admin", "secret": "REPLACE_ADMIN"},
  {"login": "riley", "user": 1, "role": "sales", "purposes": ["sales"], "secret": "REPLACE_SALES"},
  {"login": "maya", "user": 2, "role": "fulfillment", "secret": "REPLACE_FULFILLMENT"},
  {"login": "sam", "user": 3, "role": "buyer", "secret": "REPLACE_BUYER"},
  {"login": "noah", "user": 4, "role": "finance", "secret": "REPLACE_FINANCE"},
  {"login": "pat", "user": 2, "role": "project_manager", "secret": "REPLACE_PROJECTS"},
  {"login": "kim", "user": 3, "role": "team", "secret": "REPLACE_TEAM"},
  {"login": "robin", "user": 3, "role": "support", "purposes": ["sales"], "secret": "REPLACE_SUPPORT"},
  {"login": "jo", "user": 4, "role": "production", "secret": "REPLACE_PRODUCTION"},
  {"login": "lee", "user": 3, "role": "operator", "secret": "REPLACE_OPERATOR"},
  {"login": "priya", "user": 5, "role": "people", "secret": "REPLACE_PEOPLE"},
  {"login": "till", "user": 2, "role": "cashier", "secret": "REPLACE_CASHIER"},
  {"login": "shop", "user": 5, "role": "store_manager", "secret": "REPLACE_STORE"}
]
```

Set `BINNENKERN_IDENTITIES` to its absolute path and start the app. The browser then asks for a login and its secret. Without this file and without an administrator who chose a password, everyone who can reach the app has full access.

## What is missing

The main gaps:

- Undoing a credit note, a return or the use of a credit. All three are final.
- Restocking goods billed by a version from before credit notes. Credit those without a return, then count the stock.
- Counting all assets in one go, sending an asset in use back to its supplier, and a second depreciation plan for tax.
- Taking back a part of the units that were finished together, overhead costs beyond the rate of a workstation, and moving the operations of one order by hand on the capacity plan.
- A reorder level per warehouse, receiving part of a transfer, and delivering one order from two warehouses at once.
- Undoing a filed tax return.
- A discount for paying early.
- Coupons with a code, and a page where suppliers enter their own prices.
- Sending the statements of many customers at once.
- Asking customers how satisfied they are, and a return or credit note straight from a warranty issue.
- An agreement that charges for what was used, or raises its price each year.
- Tax tables for payroll. The app has no rules for any country, so the example rules must be replaced with your own, and it sends nothing to a tax office or a bank.
- Correcting a pay run after the wages are paid, and a yearly statement per employee.
- A plan for how busy each person is.
- A till that works without a connection. An unfinished sale stays on the device, but it needs the server to be paid. A card terminal and a cash drawer are not connected either: you type what the terminal took.
- Sales on account, gift cards and loyalty points at the till, a return without a receipt, bar codes with a weight in them, and prices that include tax. A cashier can look up every till sale, because a customer may return goods at another till.
- Bank feeds, rules for bank lines that return each month, and splitting one entry over several bank lines.
- Changing the lines of a document from a list. Open the document for that.
- Texts in more languages than English and Dutch, and a Dutch text that a native speaker has checked. Claude wrote the Dutch. An administrator can add and correct both in the app, but nothing is translated by itself, an import cannot be undone in one step, and languages that run from right to left are left out. What people type, such as names of products and terms, stays as they typed it.
- Books of the first company in a currency other than dollars, money that one of your companies lends to another, and exchange rates that arrive by themselves. You enter the rates.
- Undoing freight and duty that is part of the value of goods, a formal cash flow statement, and departments on wages and depreciation.
- Sharing the value of one deal between several people, targets in numbers of deals or in products, and taking a merge apart again.
- Saving at a very large scale. Saves that arrive together are written in turn, and share one step to the disk where they can. Reading is not the limit: with PostgreSQL, long lists stay in the database and totals per day are kept with every save. On a laptop with 10.8 million records, the server started in 0.4 seconds and screens and reports took 0.03 to 0.2 seconds, the same as with one million. The account of a customer with 50,000 invoices took 0.3 seconds, and a tax return over 800,000 lines 4. `BK_SCALE=40000 go test -run TestScale -v .` repeats the measurement. Set `BK_COMMERCE_DB` to an empty database for it.

## Update it

The app opens data saved by an earlier version. Workspaces in `app/.data` need no command. With PostgreSQL, set `BINNENKERN_DATABASE_URL`, take a backup and run:

```sh
go tool binnenkern plan -app app
go tool binnenkern migrate -app app -base VERSION
```

The plan lists every change and prints the version to use in the second command.

## Change it

The whole app lives in `app/`. `registry.json` defines records, `app.json` defines actions, workflows, roles and reports, and `pages/` and `components/` hold the HTML. There is no frontend build.

```sh
go test ./...
bash postgres.sh
```

The second command needs a local PostgreSQL server that lets you create databases. It removes its test database when it finishes. Both also run on GitHub after every push.

Two saved lists show what a change does to the rules. When a difference is meant, save the list again and commit it with the change.

- `app/rights.txt` says what each role may open, read, change and run, and what holds every action back: `go run ../binnenkern/cmd/binnenkern rights -app app -save app/rights.txt`
- `testdata/offers.txt` says in which states of the example each action is offered: `BK_SAVE=1 go test -run TestOffers .`
