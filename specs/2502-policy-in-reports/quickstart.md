# Quickstart: check policy results in `cost projected`

1. Install a pricing plugin and the tag-policy plugin in a scratch `FINFOCUS_HOME`,
   and set `FINFOCUS_PLUGIN_TAG_POLICY_POLICY_FILE` to a rule file.
2. Run `finfocus cost projected --pulumi-json preview.json --pulumi-state state.json`.
   A failing resource shows `mandatory fail`, and its reason is listed below the table.
3. Run `finfocus policy check` with the same files. The rule rows match.
4. Remove the plugin and run step 2 again. The output matches the last release.
