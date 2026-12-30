# Data model

Each report groups rules by source and ID. A rule aggregates outcome counts,
priced monthly totals, nullable percentage and failed IDs. Source errors count
unknown resources even when no rule names are available.

Under the billed basis a rule also records the basis of its priced amounts and
the count of resources that kept list price after a failed bill lookup. The
report lists those lookups in `basisErrors`, apart from source errors. Pricing
has a five-minute deadline and returns no report when it expires.

An invalid evaluation keeps the outcomes that are valid on their own. A rule
answered twice keeps its most severe failure. A rule that also has an invalid
outcome keeps only a failure. The resource counts as unknown
for every rule it has no usable outcome for.
