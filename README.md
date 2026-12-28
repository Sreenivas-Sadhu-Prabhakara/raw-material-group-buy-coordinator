# Raw-Material Group-Buy Coordinator

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**: free, open-source tools for micro and small businesses in India and the Philippines.

Individually, artisans buy yarn, clay, beads or abaca in tiny lots at retail prices. Pooled, they would reach the supplier's wholesale price, but keeping the pledges, the threshold and the split straight by hand fails. This single-binary tool opens a group-buy, takes members' pledges, says whether the pooled quantity reaches the wholesale tier, then splits the cost and organises pickup, with a per-member share that anyone can check line by line.

Explainer: <https://sreenivas-sadhu-prabhakara.github.io/raw-material-group-buy-coordinator/>

## What it does

- **Group-buy**: market (India ₹ / Philippines ₱), material, the unit it is sold in, supplier, coordinator, the supplier's **price tiers** (from quantity X, every unit at price P, before tax), an optional retail price, an optional GST/VAT rate *you* enter, a pledge closing date and pickup points.
- **Pledges**: each member's quantity, pickup point, contact, and GST/VAT registration with GSTIN/TIN. The same name typed another way (case, spaces, punctuation) is refused. Two pledges with the same contact, or names that look alike ("A. Rao" and "Asha Rao", "Asha" and "Asha Rao"), are flagged as possibly one member counted twice. A withdrawn pledge stays on the list, struck through, and does not count.
- **Threshold**: the total of the pledges that still stand, the tier it reaches, how much the next tier needs (and, when ordering up to it would cost less in total than the quantity pledged, says so with both amounts), and the members whose dropping out alone would lose the tier. Tiers are applied **all-units**: the whole order at the highest tier reached.
- **Shares**: goods and tax split by quantity, each shared cost (freight, loading) by quantity or equally. Each part is rounded down to the paisa/centavo and the leftovers go one each to the largest remainders, ties to the earlier pledge, so **every column adds up exactly** to the bill. Each member's share before tax is compared with the same quantity at retail; a share that costs **more** than retail is flagged, and with no retail price entered no saving is shown.
- **Estimate to invoice**: shares are stamped *ESTIMATE* (from the quoted tier) until the supplier's invoice is entered. Placing the order **freezes the quote and the pledges**. After delivery the invoice is re-split by what each member actually received. A short delivery, an invoice quantity different from the order, or an invoice price different from the quoted tier is named with its value. Closing the buy makes the shares *FINAL*.
- **Tax invoices**: for each member, whether the GST/VAT in their share can be claimed and why, with the rule. It also prepares an **invoice request** for the supplier: a separate line for each registered member who wants an invoice in their own name, and one pooled line for the rest.
- **Pickup lists**: one per pickup point with quantity and amount due, ticked off as goods are handed over.
- Downloads (CSV) of the shares, the invoice request and the pickup lists. Cells that a spreadsheet would read as a formula are neutralised. Filenames carry the buy id, never a member's name.

All money is integer paise/centavos and quantities are integer thousandths of the unit. No float touches money.

## Who it's for

Cluster leads, self-help groups, cooperatives and informal maker groups in India and the Philippines who buy a common input (yarn, clay, glaze, beads, abaca, dye, cane) and want the wholesale price without arguments about who owes what.

## The named rules it implements

| Rule | Instrument | What the tool does | Source (checked 29 Dec 2026) |
| --- | --- | --- | --- |
| Input tax credit is taken by the registered person a supply is made to, who is in possession of the tax invoice | Central Goods and Services Tax Act, 2017, s.16(1) and s.16(2)(a) | Tells a member on the pooled invoice that the GST in their share is not claimable by them, and tells a member who has their own invoice that they can claim only on that invoice, if the other conditions are met | [Tally summary of s.16](https://tallysolutions.com/gst/section-16-cgst-act-itc-eligibility/); [ICSI module](https://www.icsi.edu/media/webmodules/customs%20laws/Input_Tax_Credit_CGST.pdf) |
| A tax invoice carries the recipient's name, address and GSTIN or UIN, if registered | CGST Rules, 2017, rule 46 | Puts each registered member who wants their own invoice on a separate invoice-request line with their GSTIN; checks the GSTIN's shape and check character | [CBIC, rule 46](https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/rules/cgst_rules/active/chapter6/rule46_v1.00.html) |
| Input VAT is creditable when supported by a VAT invoice; the invoice shows the purchaser's name and TIN; since the Ease of Paying Taxes Act the invoice, not the official receipt, is the document | National Internal Revenue Code of 1997 ss.110(A) and 113, as amended by RA 11976 | Same per-member note for the Philippines; the entry's "official receipt handling" is replaced by sales-invoice handling because of RA 11976 | [RA 11976, Senate](https://web.senate.gov.ph/republic_acts/ra%2011976.pdf); [PwC, "EoPT invoicing, clarified"](https://pwc.com/ph/en/tax/tax-publications/taxwise-or-otherwise/2024/eopt-invoicing-clarified.html) |
| The GST or VAT **rate** on the material | Not shipped | You type it. The shares say it is your figure ("check current rules"), and with no rate typed the estimate leaves tax out and says so | none: deliberately not looked up |

The sources for s.16 are secondary summaries; the statute text itself was not opened. Check the wording against the official Act.

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
go build -o groupbuy .
./groupbuy -addr 127.0.0.1:8080 -data ./raw-material-group-buy-coordinator-data.json
# tests
go test ./...
```

Open the address it prints. The data file is created on the first save, written atomically (temporary file, then rename) with permissions `0600`. An empty, cut-off or foreign data file is refused at start-up rather than opened as an empty register.

**Who can read the data:** the file holds members' names, phone numbers and tax numbers. Anyone with access to your user account on that computer, or to wherever you copy the file, can read it. Nothing is sent anywhere.

## Scope and accuracy (what it does NOT do)

- It does not look up or verify any tax rate, and does not check that a GSTIN or TIN is registered; it checks shape only (and the GSTIN check character).
- The invoice request is **this tool's own working layout**, not a prescribed form. The supplier's invoices must meet the invoicing rules themselves.
- It does not decide whether a GST/VAT-registered coordinator who claims the credit on a pooled invoice is then making a taxable supply to the members. It says so and points to a tax adviser.
- When some members are invoiced separately, the actual shares are still split from the total of all invoices by quantity received. A member's own invoice can differ by a few paise from their line here, and what they owe the supplier is what their invoice says.
- Tax on freight or other shared costs is not separated out: shared costs are entered as paid.
- Pricing is all-units tiers only. It does not handle incremental (slab) pricing, pack-size rounding, or a supplier's minimum order value in money.
- No payment tracking, no messages, no sync between devices. The data lives in one file on one computer.
- It does not make anyone compliant or eligible for a credit.

Related Open MSME tools for craft groups: [craft-order-material-requirement-reorder](https://sreenivas-sadhu-prabhakara.github.io/craft-order-material-requirement-reorder/) (what material an order needs), [living-wage-craft-pricing-calculator](https://sreenivas-sadhu-prabhakara.github.io/living-wage-craft-pricing-calculator/).

MIT licence.
