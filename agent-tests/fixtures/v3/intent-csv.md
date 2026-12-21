# Invoice CSV export

## Goal

Customers can download their invoices from the api as a CSV file.

## Success criteria

1. A caller can write invoices as CSV, with the invoice number, the customer, the status, and the total in cents (I check)
2. `go test ./...` passes in the api repository (I check)

## Assumptions

Voiding a draft and crediting an issued invoice stay as they are.

## Conflicts

## Questions
