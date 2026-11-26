# Reinvestment strategies

A strategy is what a projection does with its cash: what it buys with spare cash, what it sells when cash
runs short, and what its cash earns. Set strategies up under **Assets › Reinvestment strategies**; a
projection runs one, chosen on **Projections › Settings**, or none.

## Three kinds

- **Hold to maturity:** buy nothing. Every bond is held until it matures, and cash from maturities and
  coupons stays in cash, earning the cash rate. A projection with no strategy runs this way.
- **Buy a fixed mix:** each month, the cash above the minimum is invested across the bonds in the table,
  by share.
- **Keep a target mix:** the same, and also, at each rebalancing, the portfolio is sold down or bought up
  so that each bucket stays near its target share.

A fixed mix steers only new money: the portfolio as a whole drifts as bonds mature, default and change in
value, and nothing is ever sold to correct it. A target mix is worth its extra trading when the shape of
the whole portfolio matters (a duration or rating profile to hold through the projection), not just where
new money goes. It costs realised gains and losses and trading costs at each rebalancing.

When new money and the targets disagree, the page says so: in the months between rebalancings the
portfolio drifts toward What it buys, and each rebalancing pulls it back, so a bucket's share moves in a
sawtooth around its target rather than sitting on it. Setting the shares in What it buys close to the
targets keeps the teeth small.

The page shows only the chosen kind's inputs. Switching kinds keeps the other kind's values while the page
is open, and saves only the kind chosen.

## What it buys

A row per bond the strategy may buy: its name, term, rating, coupons a year, whether its coupon is fixed or
floating (a floating coupon resets to a tenor of the interest rate scenarios), its spread over the
risk-free curve (blank: read from the spread table by rating and years to maturity), its sector, and its **share**: the
part of each month's spare cash it gets. The last row is cash, the share kept uninvested. The shares make
100%.

The table is the mix. When a file changes the mix from a later projection year, **Change the mix later**
shows each change, a row of new shares that apply from that year on; the table applies until then.

## Target mix (Keep a target mix)

The target mix splits the portfolio into buckets. A bucket is the portfolio's bonds of the ratings it
names (blank: any rating) with more than **Term from** and at most **Term to** years left to maturity.
Each bucket has a **target**, the share of the portfolio's value it should hold; the targets make 100%.
At each **Rebalancing**, a bucket more than the tolerance above its target sells some of each of its
bonds, and one more than the tolerance below buys the bonds ticked under **Buys**, in equal amounts. In
other months, spare cash is invested by the shares in What it buys. **One bucket per bond** builds a
bucket for each bond of What it buys, its target the bond's share. When a file changes the targets from a
later year, **Change the targets later** shows them, as the mix's.

## When cash runs short

When cash falls below its minimum, the strategy sells a slice of every bond, sells the shortest or the
longest first, sells those with the biggest losses or gains first, or borrows at the borrowing rate (up to
an optional limit, selling beyond it).

## Advanced

- **Read from a file:** the bonds it buys from a CSV (one record each, read through a file format) instead of
  the table. Shares are still set on the page, by bond name; shares in the file's own share column show as
  the file gives them, and **Move them here…** brings them into the strategy.
- **Trading:** when it first trades, the smallest trade, trading costs and the most cash it keeps.
- **Spreads:** the new money spread table, and a long-term table it grades to.
- **Costs of what it buys:** a bond the strategy buys is charged an investment expense and defaults as the
  portfolio's own holdings do, unless the strategy gives its own rates here.

## Saved like assumption sets

Strategies are files, as assumption sets are: keep several, each a full strategy or a variant of another.
**Duplicate** makes a copy, or a file that extends the strategy and changes only what differs. **Remove**
is refused while a projection runs the strategy, and deletes its file only when you tick the box and
nothing else reads it.
