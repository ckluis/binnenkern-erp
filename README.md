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

Open [sales orders](http://127.0.0.1:8183/app/orders). The local demo gives every caller editor access, so keep it on loopback.

## What works today

- **CRM:** accounts, contacts, a deal pipeline, tasks, customer success and a forecast.
- **Order to cash:** winning a deal books a sales order. Delivery creates an invoice and a journal entry. A confirmed full payment closes the invoice.
- **Purchase to payment:** the server records who requested a purchase, and a different employee has to approve it. Receipt creates a supplier bill and a journal entry.
- **Roles:** fulfillment, finance and buyer each see their own documents and actions.

## What is missing

- Line items, products, quantities and tax. An order is a single amount.
- A chart of accounts and journal entries with more than two lines.
- Partial payments, cancellations and credit notes.
- Supplier records. A supplier is a text field.
- Inventory.
- Scale. The framework keeps business records in memory and serializes writes per application.

## Change it

The whole app lives in `app/`. `registry.json` defines records, `app.json` defines actions, workflows, roles and reports, and `pages/` and `components/` hold the HTML. There is no frontend build.

```sh
go test ./...
bash postgres.sh
```

The second command needs a local PostgreSQL server that lets you create databases. It removes its test database when it finishes.
