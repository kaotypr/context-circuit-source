# CSV writer

## Steps

1. Read the invoice type in internal/invoice.
2. Add a CSV writer and its test in internal/invoice: a header, then one row per invoice with number, customer, status and total in cents.
3. Run `go test ./...`.

## Why

The writer sits beside the plain-text summary and needs no dependency.

## Risks

A CSV without the total would disagree with the summary; the test covers it.
