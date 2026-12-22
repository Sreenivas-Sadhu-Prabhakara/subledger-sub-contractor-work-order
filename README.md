# SubLedger — Sub-Contractor Work-Order Tracker

A ledger of what petty and sub-contractors on a building site are owed. Issue work orders with the
rate fixed and snapshotted onto every measurement, keep advances in their own account, model
retention as withheld / released / forfeited, and produce a settlement statement in which every
figure can be traced back to the lines that produced it.

One binary, standard library only, runs on your own machine, **no outbound network call of any kind**.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)** — free, open-source
tools for micro and small businesses in India and the Philippines.

**Explainer and worked example:**
<https://sreenivas-sadhu-prabhakara.github.io/subledger-sub-contractor-work-order/>

---

## What it does

A small site runs on verbal rates. Steel, shuttering, plastering and plumbing are given out on a
figure agreed standing in the dust; cash goes out as advances against work nobody has measured yet;
five per cent is held back from every bill. Six months later nobody can say what is owed to whom —
and the people at the thin end of that are the least able to absorb an error.

- **The rate is written down and then frozen.** A work order is issued once — the scope in your own
  words, each item with its unit and the rate agreed for it, and the retention withheld from every
  bill under it. It is never edited and never deleted. When work is measured, the rate *in force on
  the day the work was done* is copied onto that measurement along with the unit and the retention
  rate, and the amount is computed there and then. A rate revised in September applies forward and
  cannot reach back into June.
- **Advances live in their own account.** An advance is not a payment for work. It is the builder's
  money in the contractor's pocket, recoverable whether or not anything is ever measured. The two
  balances reconcile separately, so the statement shows what was advanced, what was earned, what was
  retained and what is due as four separate facts.
- **Retention is three things, not one.** *Withheld* from a bill is the contractor's money, owed
  later. *Released* happens on a stated event — and an order will not accept a retention rate unless
  you say what that event is. *Forfeited* is money the contractor will not see and that never becomes
  payable. A work order closed with retention still held is reported as closed-but-not-settled.
- **Every balance is derived by replaying the entries.** There is no stored total anywhere in the
  data file. A correction is a new entry that references and cancels the original, carries a reason,
  and leaves both visible. A test asserts the serialised ledger contains no field whose name looks
  like a balance, at any depth, so adding a cached total breaks the build.
- **"Nothing measured" is never rendered as "nothing due".** Every outcome is a word before it is a
  figure: `nothing-measured`, `payable`, `recovery`, `nothing-due`, `settled`. When advances exceed
  measured work the statement says *"₹32,583.00 is recoverable from the contractor — money owed to
  you, not a payment"*, rather than printing a minus sign for somebody to misread.

## Who it's for

Builders and main contractors on small and medium sites in **India** and the **Philippines** — the
ones running three to thirty petty contractors with no quantity surveyor, where the person who agrees
the rate is also the person pouring the slab. And for the site clerk who has to hand a settlement
statement to somebody who cannot read a spreadsheet and will want every figure explained.

## The named rules it implements

**This tool ships no statutory rate, no threshold and no deadline.** It names two real provisions so
you know what to look up, and asks you for the figures.

| What | Named instrument | What this tool does | What it does not do |
|---|---|---|---|
| Tax deducted at source on a payment to a contractor (India) | **Section 393(1), Table Sl. No. 6(i), of the Income-tax Act, 2025** ([source](https://www.aubsp.com/income-tax-act-2025-section-393)) for a credit or payment from 1 April 2026, payment code 1023 for an individual or HUF and 1024 for others ([source](https://help.tallysolutions.com/tds-nature-of-payment-income-tax-act/)); **section 194C of the Income-tax Act, 1961** before that ([switch date](https://www.incometax.gov.in/iec/foportal/help/all-topics/e-filing-services/tds-compliance)). Checked 22 December 2026 | Offers it as a statement label, by the date of the statement; prices *your* rate and *your* thresholds; prints "check current rules" beside every figure it produces | Ships no rate and no threshold. Those depend on the payee's status, on whether a PAN was furnished, and on the finance legislation of the year |
| Who must deduct it, and when | A company, firm or society always; an individual or HUF only if last year's turnover was above ₹1 crore (business) or ₹50 lakh (profession). A single payment above one limit, or a tax year above the other, is enough; passing the year limit brings in the year's earlier payments ([who deducts](https://taxgst.in/tds-on-contractors-section-194c-rate-threshold/), [worked example of the year limit](https://taxguru.in/income-tax/section-194c-tds-payment-contractor.html), checked 22 December 2026) | Applies either of *your* thresholds, catches up on the earlier payments, and says on the settlement statement what your figures come to beside what you deducted. It never deducts by itself. A payment is the work measured since the last payment to that contractor, or the work one advance mostly covers; the year starts on 1 April in a rupee ledger, 1 January in a peso one | Does not ask who you are: an individual below the limit leaves withholding off. Holds one rate for every contractor, so check it for a firm or a missing PAN. Tax on a large advance may be due the day it is paid; the tool counts it when the work is measured |
| Expanded withholding tax on income payments to contractors (Philippines) | **National Internal Revenue Code, as implemented by Revenue Regulations No. 2-98, as amended** | The same: your label, your rate, your thresholds, sourced and confirmed by you | Ships no rate and no threshold. RR 2-98 has been amended many times |
| The certificate for Philippine withholding | **BIR Form 2307** | Names it, and links to the companion tool that tracks those certificates | Does not generate or file it |
| Retention on a sub-contract | *Contractual, not statutory* | Asks for the percentage and refuses to withhold anything without a stated release event | Asserts no customary percentage and no customary release event |
| Rounding of money | *This tool's own, stated and tested* | Integer minor units (paise / centavos) throughout; division rounds **half away from zero**, which never shorts the person being paid and is symmetric, so a reversal cancels to the paisa | Never uses a binary float for currency |

**Unverified figures are structurally blocking.** Until you tick *"I have checked the rate and the
threshold against the current rules"* and record where they came from, every settlement statement is
stamped **DRAFT** and cannot be marked final.

## Install and run

Go 1.25 or later. No dependencies outside the standard library.

```sh
# build it once, then run the binary anywhere
go build -o subledger .
./subledger

# or run it straight from the source directory
go run .

# choose a different port or data file
./subledger -addr 127.0.0.1:8137 -data ~/jobs/plot-14/subledger.json

# the checks
gofmt -l .
go vet ./...
go test ./...
```

Then open <http://127.0.0.1:8080/>. It binds to the loopback address and is not reachable from your
network unless you deliberately change `-addr`.

Start under **Contractors**, then **Issue a work order**. Nothing can be posted against a contractor
without one — an advance handed over against no written order is exactly the problem this tool
exists to end.

### What it stores, and who can read it

One JSON file at the path given by `-data`, printed at startup and shown in the interface. It holds
your contractors, your orders and every line posted under them. Written with **owner-only
permissions (0600)** and written atomically — temporary file in the same directory, then renamed —
so an interrupted write cannot corrupt what you already had. Back it up by copying that one file.

**It is readable by whoever can read that file on that machine, and by nobody else.** A PAN or TIN,
if you enter one, stays in that file: it is never written to a log and never appears in the name of
an export. Export filenames are fixed and carry no identifier.

A data file that will not parse **stops the tool** rather than being silently replaced with an empty
one. *No contractor is owed anything* is the most dangerous sentence this tool could print.

## Four tools, one job between them

This tool owns sub-contractor work orders, advances, retention and settlement, and nothing else.

| Neighbouring job | Tool |
|---|---|
| Pricing the work before the order exists | [QuickQuote — Contractor Quotation Builder](https://sreenivas-sadhu-prabhakara.github.io/quickquote-contractor-quotation-builder/) |
| Recording measurements (nos × L × B × D) and abstracting them | [DigiMB — Digital Measurement Book](https://sreenivas-sadhu-prabhakara.github.io/digimb-digital-measurement-book/) |
| Which TDS section, and which rate when there is no PAN | [TDS section & rate picker (PAN)](https://sreenivas-sadhu-prabhakara.github.io/tds-section-rate-picker-pan-206ab/) |
| The certificate for what you withheld, in the Philippines | [BIR 2307 withholding tracker](https://sreenivas-sadhu-prabhakara.github.io/bir-2307-withholding-tracker/) |

The seam is clean: a measurement book abstracts a measurement into a quantity; SubLedger takes that
quantity, prices it at the rate frozen on the work order, and carries it through retention and
advances to a settlement statement.

## Scope and accuracy — what it does NOT do

- **It ships no statutory rate, threshold or deadline.** Not for TDS, not for EWT, not for anything.
- **It files nothing and submits nothing.** No connection to the Income-tax portal, the BIR, a bank
  or any other system. It prepares a statement; you act on it.
- **It is not a measurement book.** It records the quantity measured against a priced item, not the
  dimensions behind it. Use DigiMB for the MB itself.
- **It does not price work.** Rate build-ups and quotations belong to QuickQuote.
- **It does not decide which section or which rate applies.** That question has its own tool, linked
  above, and duplicating its thresholds would put them in two places to go out of date.
- **A label you saved is yours.** If it names section 194C, a note at the top says since when that is
  out of date, and one button takes the new name. Statements then still print the old one
  for the days up to 31 March 2026. No line on a ledger changes.
- **Two things a statement now does that it did not before 22 December 2026.** With withholding on, it
  says how much tax your figures come to; earlier versions stayed silent. And a statement as at an
  earlier day leaves out the lines dated after it; earlier versions counted them.
- **The two CSV layouts are this tool's own working layouts.** Neither is a prescribed form or a
  statutory register. Check anything you intend to file against the current prescribed form.
- **It knows only what you typed in.** A measurement nobody wrote up is one this tool cannot see, and
  the statement says it has seen none rather than implying there was none to see. The write-up window
  — a month by default — is this tool's own convention and is yours to change; widening it is a
  recorded decision rather than a silent assumption.
- **It is not a labour-law or wage-register tool.** Minimum wages, muster rolls, attendance, EPF and
  SSS have nothing to do with this file. A petty contractor is treated as a contractor here, and the
  tool takes no position on whether that is the right characterisation for your arrangement — a
  question with real consequences that only your own adviser can answer on your facts.

This is a record-keeping aid for a builder's own accounts. It is not legal, tax or accounting advice,
it is not a filing service, and it makes nobody compliant with anything.

## Licence

MIT. See [LICENSE](LICENSE).
