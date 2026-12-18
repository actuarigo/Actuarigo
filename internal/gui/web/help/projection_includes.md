# Choosing what a projection includes

A projection is one pool: the products it runs, the asset portfolios backing them, and one reinvestment
strategy. Choose them on the projection's page (open it from Home): the products under **Liabilities**,
the assets under **Assets**.

- **Products:** under **Liabilities**, **Runs** picks every product, an entity or block of the structure,
  or **Custom**, where each product has its own switch. Under Custom, **Tick by tag** ticks or unticks
  every product carrying a tag.
- **Investment income:** under **Assets**, the **Asset selection** is **A fixed rate**, earned on the
  reserves with no assets projected, or **Portfolio**, the asset portfolios' projected income. Choosing
  one adds financial statements to the projection.
- **Asset portfolios:** with **Portfolio**, include the portfolios to pool, each with its own switch, or
  by tag the same way.
- **Reinvestment strategy:** one of the model's strategies, or **None** (hold to maturity, keep cash in
  cash). **Scale opening assets** scales the opening assets to the reserves, or to the reserves plus
  surplus, if you choose.

## Tags

Tags are labels on products and portfolios: the treaty or legal entity each belongs to, say `treaty_a` or
`reinsurer_a`. They mean nothing to the calculation; they are there to select by. A projection of one
treaty ticks the products and portfolios tagged with it.

## Segments

There is no segmentation inside a projection: the selected portfolios are one pool backing every selected
product, with one cash account and one strategy, and one set of statements. To look at a segment (a treaty,
a legal entity), make a projection for it (**New projection** on
Home) and include only its products and portfolios.
