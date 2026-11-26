# Asset portfolios

An asset portfolio is a set of assets held at the valuation date and the assumptions they are valued
on. Set them up under **Assets › Portfolios and assumptions**. A model may hold any number of
portfolios: one per treaty, per legal entity, per fund. A projection pools the ones it selects (on
**Projections › Settings**) and earns their projected income when its investment income is **From the
asset portfolios**.

## What a portfolio is

- **Holdings files.** One or more files of the assets held at the valuation date: bond holdings, external
  asset holdings (assets a vendor projected), and the external assets' cash flow files. Each file is read
  through a file format (**Assets › File formats**), which says what it holds. See them all, file by file,
  under **Assets › Holdings files**: records read, accepted and rejected, par, book and market value, and
  where the files do not agree (an external holding with no cash flows, cash flows with no holding, an
  asset id in two files).
- **Assumptions.** How the holdings default and what they cost: the rating scheme, the investment expense
  and the default rate (each one value, or varied by kind, rating, sector, portfolio or an attribute the
  holdings formats declare), the default method and a default multiplier by projection year.
- **Tags.** Labels to select by, such as the treaty or legal entity a portfolio belongs to. They mean
  nothing to the calculation.

A portfolio exists as soon as it is created. Until it has a holdings file that loads it is listed as
incomplete and left out of runs.

## Starting a portfolio

Start from the **starter portfolio** (on the empty Portfolios page) to see a working set-up before your
own data is ready: a dozen made-up rated bonds, their file format and assumptions, and a strategy that
buys two bonds by fixed shares, valued at the projection's valuation date. Replace its holdings file
with your own, or remove it, once yours loads.

Start with **New portfolio…** when your holdings are ready: give the portfolio a name and tags, start its
assumptions blank, as a copy of another portfolio's, or based on another's (so that later edits to that
one flow into it), then add its holdings files on its page. **Duplicate** makes a portfolio with the
same assumptions and no holdings files.

## Removing

**Remove** takes a portfolio out of the model, out of every projection that selects it and out of every
sensitivity that changes it. It is refused while a projection selects it alone (a projection that lists
no portfolio selects every one). Its assumptions file is deleted only when you tick the box and nothing
else reads it. Holdings and cash flow files are never deleted. A holdings file's **Remove** takes it out
of its portfolio; the file stays on disk.

## Reinvestment

Holdings files are the assets held at the valuation date. What a projection buys later is a reinvestment
strategy's: see [Reinvestment strategies](#/help/strategies).
