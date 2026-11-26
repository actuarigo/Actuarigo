# Choosing what a projection includes

A projection is one pool: the products it runs, the asset portfolios backing them, and one reinvestment
strategy. Choose them on **Projections › Settings**, under **What this projection includes**.

- **Products:** tick the products to run. A tag chip ticks or unticks every product carrying the tag.
- **Asset portfolios:** tick the portfolios to pool, the same way. They are used when the investment
  income is **From the asset portfolios**; with a **Fixed rate on reserves** no portfolio is used.
- **Reinvestment strategy:** one of the model's strategies, or **None** (hold to maturity, keep cash in
  cash), the default.
- **Investment income:** a fixed rate on the reserves, or the asset portfolios' projected income, with the
  opening assets scaled to the opening liabilities if you choose.

## Tags

Tags are labels on products and portfolios: the treaty or legal entity each belongs to, say `treaty_a` or
`reinsurer_a`. They mean nothing to the calculation; they are there to select by. A projection of one
treaty ticks the products and portfolios tagged with it.

## Segments

There is no segmentation inside a projection: the selected portfolios are one pool backing every selected
product, with one cash account and one strategy, and one set of statements. To look at a segment (a treaty,
a legal entity), make a projection for it (**New projection** on
Home) and tick only its products and portfolios.
