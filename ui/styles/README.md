# Board styles

The production visual system is imported from Sienna, the Kilantis design
system, copied into `design-system/`. Its gold light theme, Yale dark theme,
shell, controls and interaction components are shared with ordos. Board domain
components and API adapters remain here.

The shared `legacy-tokens.css` maps existing domain names to the common palette.
`app.css` contains board conversation and collection structures; it defines no
separate palette or shell.

`data-theme` on the root selects light or dark. Authentication and theme storage
remain independent of ordos. Role catalogs currently have no server query/pagination
endpoint, so their list is presented directly without simulated page controls.
