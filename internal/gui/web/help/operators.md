# Replace, scale or add to the base

A sensitivity changes one thing against the base. It is edited on the pages it changes: a product's sensitivity on the product's own page, a sensitivity over every product on the same page drawn for every product. Each input there is the usual field, with three more choices at the top of its source menu:

| In the menu | In the file | What the number becomes |
|---|---|---|
| **Base** | nothing written | what the base has: the field shows it, greyed |
| **Scale ×** | `scalar: {times: 1.2}` | the base's value × 1.2 |
| **Add +** | `additive: {plus: 0.005}` | the base's value + 0.005 |
| **Value** | `scalar: 1.2` | 1.2, whatever the base had |
| **Default** | `additive: ~` | none, on purpose (no lapses, no fee) |

Value replaces. Scale and Add work *on top of* the base: with a base mortality scale of 0.65, Value 1.2 makes it 1.2, and Scale × 1.2 makes it 0.78 (0.65 × 1.2). The field's small line says what it makes: "0.65 × 1.2 = 0.78".

A field the sensitivity changes is purple; one on Base is not. Nothing is written until something is typed: Scale left at 1, Add left at 0 and a Value equal to the base's write nothing. Base in the menu puts the base's value back.

## Where they work

× and + work on any number of the liability assumptions (a scale, an addition, an expense, a rate, a list of rates by policy year) in a file that changes another: a product's override in a sensitivity, a sensitivity's every-product file, or any assumption file that extends a base. In a file that extends nothing they are an error: there is nothing to scale.

They do not work on tables, files, choices, dates, text or switches, nor on the financials, the projection settings, treaties or sales plans. Those take a Value.

## What they apply to

The operator applies to the value the base has, in whatever form:

- **one number**: the number × or + the operand;
- **a list by policy year**: each year's value;
- **a value that varies by policy** (rules): each rule's value, the rules unchanged;
- **a value read from the in-force file** (`from_inforce`): each record's value as it is read, and the default for a blank cell;
- **codes** (`from_inforce` with `codes`): each code's value, and the default;
- **not set in the base**: the key's default, when it has one (a scale's 1, an addition's 0); otherwise it is an error, since there is nothing to apply to.

The base's own checks run on the result: a scale that ends up negative is the usual error.

## Every product

In a sensitivity on every product, × and + are the way to change each product *against its own value*. `lapse.scalar: {times: 1.10}` is "+10% on every product's lapses": a product whose own lapse scale is 0.8 runs at 0.88, one at 1.2 runs at 1.32. A Value of 1.10 would instead put every product at 1.10. On the every-product page a field on Base reads the products' value when they agree, else "each product's own", each product's value in its tooltip.

The order for a product is: its own assumptions, then the every-product file, then the product's own override in the same sensitivity. A plain value anywhere replaces everything below it.

## Chains

Operators add up along a chain of files. Base 0.65, then a file with × 1.1, then a sensitivity with × 1.2 gives 0.65 × 1.1 × 1.2. Each key takes one operator per file (`{times: 1.2, plus: 0.01}` is an error); to combine them, chain two files.

## Seeing what ran

The run log says, for each sensitivity and product, what each operator resolved to, for example `lapse.scalar 0.65 × 1.1 = 0.715` or `mortality.scalar: each of 3 rules × 1.2`. The sensitivities list says it too: "0.65 × 1.2 = 0.78".
