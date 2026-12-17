# Implementation plan

1. Read v0.8.0 typed responses in the shared unary/batch adapter. Retain the
   optional record through cache JSON, estimates, projected rows and overview.
2. Share date/phase interpretation and 90-day change summaries across renderers.
3. Extend the existing monthly forecast and dated-step logic. Preserve
   provider splits and statistical bounds, calendar data and annotations.
4. Test the plugin boundary and goldens for the CLI, overview and web.
