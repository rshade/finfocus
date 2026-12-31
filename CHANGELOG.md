# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.5.21](https://github.com/rshade/finfocus/compare/v0.5.20...v0.5.21) (2026-12-31)


### Documentation

* **analyzer:** document PULUMI_OPTION_POLICY_PACK for local packs ([#2805](https://github.com/rshade/finfocus/issues/2805)) ([3c1568e](https://github.com/rshade/finfocus/commit/3c1568ebb1938d1e8d05ac3403ede0bc6aaa9ae6))

## [0.5.20](https://github.com/rshade/finfocus/compare/v0.5.19...v0.5.20) (2026-12-31)


### Added

* **blame:** say when the minimum hides cost changes ([#2791](https://github.com/rshade/finfocus/issues/2791)) ([1f6be86](https://github.com/rshade/finfocus/commit/1f6be86bf26525535300fe96e3713387e24ea8f8))
* **cli:** add finfocus cost blame ([#2788](https://github.com/rshade/finfocus/issues/2788)) ([35a57b4](https://github.com/rshade/finfocus/commit/35a57b41b6103f473ae471ab7a430f2e837e9705)), refs [#2763](https://github.com/rshade/finfocus/issues/2763)
* **conformance:** run the finfocus-spec conformance suite from plugin conformance ([#2729](https://github.com/rshade/finfocus/issues/2729)) ([bd6c272](https://github.com/rshade/finfocus/commit/bd6c27228d144a5ca40509bcf25bb34351667644)), refs [#2578](https://github.com/rshade/finfocus/issues/2578)
* **engine:** send referenced resource inputs to plugins ([#2740](https://github.com/rshade/finfocus/issues/2740)) ([dd90161](https://github.com/rshade/finfocus/commit/dd9016161b54065f837a7ec62c855926088f62b7))
* **history:** key daily actuals by cloud resource, not only by URN ([#2746](https://github.com/rshade/finfocus/issues/2746)) ([324d3d1](https://github.com/rshade/finfocus/commit/324d3d1aa51f5c9f303351590e9e6249bdfab7da))
* **history:** save billed days whenever actual costs are fetched ([#2772](https://github.com/rshade/finfocus/issues/2772)) ([a591633](https://github.com/rshade/finfocus/commit/a591633dcd774dad79300b085edff3464d23e372)), refs [#2688](https://github.com/rshade/finfocus/issues/2688)
* **overview:** show license headroom and potential savings ([#2784](https://github.com/rshade/finfocus/issues/2784)) ([ca75005](https://github.com/rshade/finfocus/commit/ca75005864b8a43ec28a6e4937158f5338be6b43)), refs [#2393](https://github.com/rshade/finfocus/issues/2393)
* **overview:** show policy results in the terminal and dashboard ([#2792](https://github.com/rshade/finfocus/issues/2792)) ([2aca202](https://github.com/rshade/finfocus/commit/2aca2026e8cb7723fd5f9606b9fce84cd488d0cd)), refs [#2502](https://github.com/rshade/finfocus/issues/2502) [#2754](https://github.com/rshade/finfocus/issues/2754)
* **plugins:** opt in to auto-install of public pricing plugins ([#2770](https://github.com/rshade/finfocus/issues/2770)) ([0781057](https://github.com/rshade/finfocus/commit/0781057c3822a31a039f0f4aa779bef0ae0b6e13)), refs [#2473](https://github.com/rshade/finfocus/issues/2473)
* **policy:** show policy results in cost projected ([#2786](https://github.com/rshade/finfocus/issues/2786)) ([92a2295](https://github.com/rshade/finfocus/commit/92a2295fa844d37ea5b0cd20b480a1207db6fe7e))
* **policy:** weight policy failures by projected monthly cost ([#2753](https://github.com/rshade/finfocus/issues/2753)) ([68b5a87](https://github.com/rshade/finfocus/commit/68b5a87c61f027a12de2ca7a698020e33223bac9))
* **scoring:** honor scorer sessions, limits and score validity ([#2741](https://github.com/rshade/finfocus/issues/2741)) ([564e08a](https://github.com/rshade/finfocus/commit/564e08a75fa6dfbe9cec7484f969f68fa1f0d888)), refs [#2568](https://github.com/rshade/finfocus/issues/2568)
* **tag-policy:** required-tags policy plugin ([#2774](https://github.com/rshade/finfocus/issues/2774)) ([8d6e406](https://github.com/rshade/finfocus/commit/8d6e406bcee97412a3431c6ae2185256098a2e97)), refs [#2503](https://github.com/rshade/finfocus/issues/2503)
* **webui:** show license headroom on a licenses page ([#2787](https://github.com/rshade/finfocus/issues/2787)) ([8075935](https://github.com/rshade/finfocus/commit/8075935b4c91ba0b3b1aac466fbb8ddb8f2e858c))


### Fixed

* **blame:** count two-day steps and small creations in the hidden note ([#2793](https://github.com/rshade/finfocus/issues/2793)) ([a2d597d](https://github.com/rshade/finfocus/commit/a2d597dfb8f5c8f745a7e3b377fcde6bcf248419))
* **blame:** stop reporting a replaced resource as new spend ([#2794](https://github.com/rshade/finfocus/issues/2794)) ([8c3cca9](https://github.com/rshade/finfocus/commit/8c3cca900c3a9a9ffe64b9e6a5a38c97c7582077))
* **ci:** keep the spec kit upgrade from publishing wrong files ([#2773](https://github.com/rshade/finfocus/issues/2773)) ([de1d8b2](https://github.com/rshade/finfocus/commit/de1d8b2d7e38069d121493e159f931f3e10f5b0f))
* **cli:** report plugin startup failures in projected costs ([#2747](https://github.com/rshade/finfocus/issues/2747)) ([ee7cbd2](https://github.com/rshade/finfocus/commit/ee7cbd22cbcf47711d4110785dcadd62f6b18452)), refs [#2745](https://github.com/rshade/finfocus/issues/2745)
* **deps:** update astro monorepo ([#2769](https://github.com/rshade/finfocus/issues/2769)) ([6e1126b](https://github.com/rshade/finfocus/commit/6e1126bee30a2883321db1a8755e9552517ecaa6))
* **engine:** show referenced price changes in the overview ([#2756](https://github.com/rshade/finfocus/issues/2756)) ([193f80f](https://github.com/rshade/finfocus/commit/193f80fc724bbbeb05d6f7236c9c17a26ec04b8e))
* **history:** keep an upgraded day's total when a bill has no cloud ID ([#2755](https://github.com/rshade/finfocus/issues/2755)) ([c4923f1](https://github.com/rshade/finfocus/commit/c4923f18f821b521a1d42385a3d0607ecec53180))
* **history:** refuse collect on self-managed Pulumi backends ([#2789](https://github.com/rshade/finfocus/issues/2789)) ([9dbe103](https://github.com/rshade/finfocus/commit/9dbe10316fa6a91d3fa9d621d557b063bc167118))
* **ingest:** reject Pulumi previews with error diagnostics ([#2743](https://github.com/rshade/finfocus/issues/2743)) ([1e154b2](https://github.com/rshade/finfocus/commit/1e154b272a1c57c13e23fac633a9950a7bc2d450))
* **overview:** include planned new resources in the terminal preview ([#2798](https://github.com/rshade/finfocus/issues/2798)) ([f46b0be](https://github.com/rshade/finfocus/commit/f46b0be6e0aa115887a5e7442f9e6b00fff51404))
* **policy:** fail incomplete policy checks by default ([#2780](https://github.com/rshade/finfocus/issues/2780)) ([e71fcbc](https://github.com/rshade/finfocus/commit/e71fcbc86b8347e5cac3ab2bfe45ae9d48a12d1b))
* **policy:** keep reported failures and match the CLI on the dashboard ([#2764](https://github.com/rshade/finfocus/issues/2764)) ([ebc4808](https://github.com/rshade/finfocus/commit/ebc4808549d38c2dc4326c468865fa89cb0ca98c))
* **webui:** keep focus when the unpriced link hides ([#2797](https://github.com/rshade/finfocus/issues/2797)) ([a86fbe5](https://github.com/rshade/finfocus/commit/a86fbe5c1e32a5b3ae970e9782123e4a099e28bd))


### Dependencies

* update go dependencies ([#2760](https://github.com/rshade/finfocus/issues/2760)) ([10194a8](https://github.com/rshade/finfocus/commit/10194a82b0179d3fad082129ee9dc33bdd4f9bfa))


### Documentation

* **commands:** have pick-issue report its design decisions ([#2736](https://github.com/rshade/finfocus/issues/2736)) ([76bffa0](https://github.com/rshade/finfocus/commit/76bffa0d043029e1f109336f27c7e83b01e16bf3))
* **plugins:** bring the azure-public page up to v0.3.1 ([#2733](https://github.com/rshade/finfocus/issues/2733)) ([641d6d6](https://github.com/rshade/finfocus/commit/641d6d62c8c27918e19ac628875d8937b0f18ad2))
* **roadmap:** cut v0.5.20 to three issues ([#2781](https://github.com/rshade/finfocus/issues/2781)) ([64df50c](https://github.com/rshade/finfocus/commit/64df50cdc8783b785f22104b1998b3885752fde5))
* **roadmap:** sync after the v0.5.19 release ([#2734](https://github.com/rshade/finfocus/issues/2734)) ([c2d4691](https://github.com/rshade/finfocus/commit/c2d46914bc9d05974223a284378d9d630425dc73))

## [0.5.19](https://github.com/rshade/finfocus/compare/v0.5.18...v0.5.19) (2026-12-28)


### Fixed

* **budget:** exit 1 by default and match short resource types ([004b772](https://github.com/rshade/finfocus/commit/004b772ad5bb34e31b1b9a88d04486fc190d5205))
* **cli:** report invalid command inputs as validation errors ([#2684](https://github.com/rshade/finfocus/issues/2684)) ([6cd8df7](https://github.com/rshade/finfocus/commit/6cd8df79d296a4c0eb9176e2ccf0e70d7f0afe47))
* **docs:** patch domutils and css-what advisories in the site build ([#2726](https://github.com/rshade/finfocus/issues/2726)) ([9a29642](https://github.com/rshade/finfocus/commit/9a296427f52b7c46430fd57374b34bb23ee2484f))
* **e2e:** run end-to-end tests on the pinned plugin ([#2702](https://github.com/rshade/finfocus/issues/2702)) ([a6c0c64](https://github.com/rshade/finfocus/commit/a6c0c64f454672c9955518df96347d4be974bd3a))
* **engine:** separate cached prices when the plugin set changes ([#2713](https://github.com/rshade/finfocus/issues/2713)) ([3ac4baa](https://github.com/rshade/finfocus/commit/3ac4baa42dfe50532757747a526f4d4349044c58)), refs [#2678](https://github.com/rshade/finfocus/issues/2678)
* **history:** keep one cost history for a symlinked parser project ([#2704](https://github.com/rshade/finfocus/issues/2704)) ([e5c0337](https://github.com/rshade/finfocus/commit/e5c0337b90bb070839358a4dedff997ae887d7f6)), refs [#2681](https://github.com/rshade/finfocus/issues/2681)
* **history:** keep stored bills when collect-daily estimates them ([#2701](https://github.com/rshade/finfocus/issues/2701)) ([385890f](https://github.com/rshade/finfocus/commit/385890f2770437cf30e6c8ec057f4456fe57ced5))
* **ingest:** preserve known fields in Terraform plan blocks ([#2714](https://github.com/rshade/finfocus/issues/2714)) ([914bbe4](https://github.com/rshade/finfocus/commit/914bbe4cbc9546fa935eee0cb5fed7aa750ebc98)), refs [#2693](https://github.com/rshade/finfocus/issues/2693)
* **web-ui:** download the asset register from the Overview ([#2707](https://github.com/rshade/finfocus/issues/2707)) ([d8a2893](https://github.com/rshade/finfocus/commit/d8a2893358642d1a3a869ff89fc8b5eefab7de5e)), refs [#2646](https://github.com/rshade/finfocus/issues/2646)
* **web-ui:** log view errors without a dynamic format string ([#2727](https://github.com/rshade/finfocus/issues/2727)) ([9c60ec6](https://github.com/rshade/finfocus/commit/9c60ec687dff9a554fc378cdd96205cafec9d84b))
* **web-ui:** show the cost breakdown on the What-If page ([#2719](https://github.com/rshade/finfocus/issues/2719)) ([0981a50](https://github.com/rshade/finfocus/commit/0981a50a35ddf0525f0ac29873075375249d90cf)), refs [#2648](https://github.com/rshade/finfocus/issues/2648)
* **web:** add a page to compare two stacks ([#2703](https://github.com/rshade/finfocus/issues/2703)) ([55db786](https://github.com/rshade/finfocus/commit/55db786e0df3ce755a3cf90fe6e81df490315b04)), refs [#2647](https://github.com/rshade/finfocus/issues/2647)
* **web:** keep long names readable and Cost columns in view ([#2695](https://github.com/rshade/finfocus/issues/2695)) ([9fd7c27](https://github.com/rshade/finfocus/commit/9fd7c27ff3a6c7f532c222bbba6f3d2cab5af432))
* **web:** stop the dashboard without waiting on an unused connection ([#2709](https://github.com/rshade/finfocus/issues/2709)) ([25714fe](https://github.com/rshade/finfocus/commit/25714fe599f417884e55c0068210949c21adf339))


### Dependencies

* adopt finfocus-spec v0.8.9 ([#2708](https://github.com/rshade/finfocus/issues/2708)) ([293eab1](https://github.com/rshade/finfocus/commit/293eab18b99cac7660deb7cad502e4a37c37dac3))
* update go dependencies ([#2705](https://github.com/rshade/finfocus/issues/2705)) ([f95b359](https://github.com/rshade/finfocus/commit/f95b3596f82e2a824ec06ccc89abc06080d66530))
* update go dependencies ([#2725](https://github.com/rshade/finfocus/issues/2725)) ([6199f15](https://github.com/rshade/finfocus/commit/6199f154dae579275f44e51c2b04143fbedcf271))


### Documentation

* **aws-ce:** describe S3 bucket cost and the v0.1.7 limits ([#2685](https://github.com/rshade/finfocus/issues/2685)) ([ec36770](https://github.com/rshade/finfocus/commit/ec36770d227155b6f467ffdde3cb5c4bb49a9a5c))
* check generated CLI pages with Vale.Terms ([#2721](https://github.com/rshade/finfocus/issues/2721)) ([626b5ba](https://github.com/rshade/finfocus/commit/626b5ba140981bdb01500fabf61220ba17e2db20))
* **ci:** keep queued deploys when daily collection starts ([#2698](https://github.com/rshade/finfocus/issues/2698)) ([53a46d1](https://github.com/rshade/finfocus/commit/53a46d1b740c036017d820eed923a4c1225ee1e0))
* **ci:** schedule daily cost collection and warn on public caches ([#2697](https://github.com/rshade/finfocus/issues/2697)) ([0ff069f](https://github.com/rshade/finfocus/commit/0ff069f79f68bdb4f6e26ed29b92b2378e15a592)), refs [#2690](https://github.com/rshade/finfocus/issues/2690)
* raise diagram node text contrast ([#2694](https://github.com/rshade/finfocus/issues/2694)) ([0be058c](https://github.com/rshade/finfocus/commit/0be058cb5fc44ccf14357ae34946978253b9e4f9)), refs [#2213](https://github.com/rshade/finfocus/issues/2213)
* restore Google.Spacing and Google.LyHyphens to error ([#2712](https://github.com/rshade/finfocus/issues/2712)) ([a8c79a9](https://github.com/rshade/finfocus/commit/a8c79a9e09c32a72a0a82114c74fd95ce0801970)), refs [#2230](https://github.com/rshade/finfocus/issues/2230)
* restore Vale.Spelling and Vale.Terms to error ([#2718](https://github.com/rshade/finfocus/issues/2718)) ([0728820](https://github.com/rshade/finfocus/commit/07288201d27a61a1a02da52f0e803d0cf628ad17))
* **roadmap:** sync for the v0.5.19 bug-fix release ([#2682](https://github.com/rshade/finfocus/issues/2682)) ([e823940](https://github.com/rshade/finfocus/commit/e823940497bd062e6dc7490306630b797a19179e))

## [0.5.18](https://github.com/rshade/finfocus/compare/v0.5.17...v0.5.18) (2026-12-27)


### Added

* **cli:** compare the cost of two stacks of one project ([#2644](https://github.com/rshade/finfocus/issues/2644)) ([81b4c97](https://github.com/rshade/finfocus/commit/81b4c9724eb4b88d9d3113c933635cfe780b8b32))
* **cli:** export a stack's resources as an asset register ([#2643](https://github.com/rshade/finfocus/issues/2643)) ([e1361b4](https://github.com/rshade/finfocus/commit/e1361b4f92ec2456884416385b1a16bac3bb44c7))
* **cli:** warn when installed plugins have newer releases ([#2625](https://github.com/rshade/finfocus/issues/2625)) ([21246b1](https://github.com/rshade/finfocus/commit/21246b1bc675cd9ace2da466fed255c1b8cfdccd))
* **conformance:** compare a plugin's manifest spec_version with GetPluginInfo ([#2633](https://github.com/rshade/finfocus/issues/2633)) ([21809ab](https://github.com/rshade/finfocus/commit/21809abee3d9a6b9ff75cf112db21acad0fbcdfa))
* **cost:** show what a resource costs over its support lifetime ([#2642](https://github.com/rshade/finfocus/issues/2642)) ([99ad743](https://github.com/rshade/finfocus/commit/99ad74377ed7ba01a49b499a4721840df885de2a))
* **engine:** fill support dates and vulnerability counts from source plugins ([#2637](https://github.com/rshade/finfocus/issues/2637)) ([252a50f](https://github.com/rshade/finfocus/commit/252a50f2fb20714cecec5a84c1adbfc665460d89)), refs [#2566](https://github.com/rshade/finfocus/issues/2566)
* **engine:** show the cost breakdown a plugin reports ([#2636](https://github.com/rshade/finfocus/issues/2636)) ([203cea4](https://github.com/rshade/finfocus/commit/203cea4c0458203ae57b4bd2e49757151645223a))
* **engine:** skip Supports for resources a plugin does not advertise ([#2634](https://github.com/rshade/finfocus/issues/2634)) ([020be36](https://github.com/rshade/finfocus/commit/020be36383cfc16f444660a4f1f24c83ea389d6a)), refs [#2564](https://github.com/rshade/finfocus/issues/2564)
* **estimate:** show how a What-If change moves a resource's support phase ([#2639](https://github.com/rshade/finfocus/issues/2639)) ([d3e0750](https://github.com/rshade/finfocus/commit/d3e07509500d514a99cf4f92d171308d7575612c)), refs [#2388](https://github.com/rshade/finfocus/issues/2388)
* **ingest:** price parser plugin inputs in cost projected and web overview ([#2630](https://github.com/rshade/finfocus/issues/2630)) ([e178fad](https://github.com/rshade/finfocus/commit/e178fade46134a8c82c9bbfb068032e25416f35d)), refs [#2572](https://github.com/rshade/finfocus/issues/2572)
* **overview:** mark actual costs a plugin estimated ([#2635](https://github.com/rshade/finfocus/issues/2635)) ([4c8a24b](https://github.com/rshade/finfocus/commit/4c8a24bff247e95515e6effa0ff884cbfa593ca0))
* **plugins:** resolve Pulumi HCL types for workloads and carbon ([#2668](https://github.com/rshade/finfocus/issues/2668)) ([2e1dfdd](https://github.com/rshade/finfocus/commit/2e1dfddd4f653923687535b81abe1a6e03e33d2d)), refs [#2659](https://github.com/rshade/finfocus/issues/2659)
* **recommendations:** show the sustainability impact of a recommendation ([#2638](https://github.com/rshade/finfocus/issues/2638)) ([0b4edfa](https://github.com/rshade/finfocus/commit/0b4edfaa42fa81d3e2e6a1b4b3824212b8b9d8fe))
* **recommendations:** warn when a commitment outlasts standard support ([#2641](https://github.com/rshade/finfocus/issues/2641)) ([fbca19c](https://github.com/rshade/finfocus/commit/fbca19ca081fb9cc0d5e69609a9654a5f317783c)), refs [#2390](https://github.com/rshade/finfocus/issues/2390)
* **scoring:** send support phase and vulnerability counts to scorers ([#2640](https://github.com/rshade/finfocus/issues/2640)) ([f846b74](https://github.com/rshade/finfocus/commit/f846b74043b52e48941976e24eee0e2fbdf7a019)), refs [#2392](https://github.com/rshade/finfocus/issues/2392)
* **web-ui:** clarify parser project pricing in the overview ([#2631](https://github.com/rshade/finfocus/issues/2631)) ([a08b67c](https://github.com/rshade/finfocus/commit/a08b67cc8f990b73c73fddf9a2e9265e250ac9ca))


### Fixed

* **cli:** export the whole month-to-date cost of a billed resource ([5322ee3](https://github.com/rshade/finfocus/commit/5322ee375a473f04b16749825712c59cf5bbd719))
* correct filters, estimate marks, and secrets in cost output ([#2675](https://github.com/rshade/finfocus/issues/2675)) ([339f9b9](https://github.com/rshade/finfocus/commit/339f9b9cc6128bc9cff089e0155dc2f386820c29))
* **history:** give each template its own cost history ([#2673](https://github.com/rshade/finfocus/issues/2673)) ([53cb4fc](https://github.com/rshade/finfocus/commit/53cb4fcf41e12f534bac29355fa3df7316f743c1))
* **lint:** satisfy golangci-lint 2.16.0 ([#2664](https://github.com/rshade/finfocus/issues/2664)) ([7cd1c22](https://github.com/rshade/finfocus/commit/7cd1c226b3c0b43948b52f7fec3bf37c53601435))
* **web:** accept --parse-option for parser projects ([#2672](https://github.com/rshade/finfocus/issues/2672)) ([cb7b828](https://github.com/rshade/finfocus/commit/cb7b82858ef496ca2df2bedf1b89185e418c1b3c))
* **web:** match launch filters by the Overview rule on every page ([#2677](https://github.com/rshade/finfocus/issues/2677)) ([8197494](https://github.com/rshade/finfocus/commit/8197494b73a978e0d4d0ff0d7aa3b1d576fd34c4))
* **web:** price parser projects on every dashboard page ([#2674](https://github.com/rshade/finfocus/issues/2674)) ([7b1136d](https://github.com/rshade/finfocus/commit/7b1136df7442fb6fddfc7dfcfd1683840df8741b))


### Dependencies

* bump finfocus-spec to v0.8.7 ([#2628](https://github.com/rshade/finfocus/issues/2628)) ([9ef0fa2](https://github.com/rshade/finfocus/commit/9ef0fa2bb6d651e57b97c621f6e656310e45b99a))
* bump finfocus-spec to v0.8.8 ([#2652](https://github.com/rshade/finfocus/issues/2652)) ([c2a865d](https://github.com/rshade/finfocus/commit/c2a865d53b8e5862c7b924c25cc3bb26a86a6476))
* update go dependencies ([#2663](https://github.com/rshade/finfocus/issues/2663)) ([6382b29](https://github.com/rshade/finfocus/commit/6382b296606f1105be21f7de363bb9b021378f81))
* update go dependencies ([#2666](https://github.com/rshade/finfocus/issues/2666)) ([9cb62ed](https://github.com/rshade/finfocus/commit/9cb62edba34c7ba11cae5965d9e3a5e90629a3a6))


### Documentation

* record the AI spend attribution decision ([#2651](https://github.com/rshade/finfocus/issues/2651)) ([db98f6b](https://github.com/rshade/finfocus/commit/db98f6be9c0d114e31972639391cf3913481e1e8)), refs [#2381](https://github.com/rshade/finfocus/issues/2381)
* **roadmap:** add the plugin freshness issues ([#2623](https://github.com/rshade/finfocus/issues/2623)) ([499e748](https://github.com/rshade/finfocus/commit/499e748982726a896564a489f8b71811723945a4))
* **roadmap:** name a milestone for every open issue ([#2616](https://github.com/rshade/finfocus/issues/2616)) ([693bad9](https://github.com/rshade/finfocus/commit/693bad97bf78ea1d5ec3b098594cc95d919ad5f3))
* **web:** add a tailnet dashboard container example ([#2657](https://github.com/rshade/finfocus/issues/2657)) ([3bf4787](https://github.com/rshade/finfocus/commit/3bf47871efa83d75a5b4040a67463aaa02d52ebb))
* **web:** say that a team can share the dashboard ([#2658](https://github.com/rshade/finfocus/issues/2658)) ([e467ef0](https://github.com/rshade/finfocus/commit/e467ef0a3fec18c417bed494a2676045534b3af5))

## [0.5.17](https://github.com/rshade/finfocus/compare/v0.5.16...v0.5.17) (2026-12-21)


### Added

* **cost:** calculate the days the bill has not posted yet ([#2595](https://github.com/rshade/finfocus/issues/2595)) ([e96c368](https://github.com/rshade/finfocus/commit/e96c36863c2457fc27c4c3b15cc894126319a3d7)), refs [#2560](https://github.com/rshade/finfocus/issues/2560)


### Fixed

* **analyzer:** print one cost line per resource unless the line changes ([#2592](https://github.com/rshade/finfocus/issues/2592)) ([5ba1f29](https://github.com/rshade/finfocus/commit/5ba1f2996df0917efe8254b5015c619706e9ef75)), refs [#2482](https://github.com/rshade/finfocus/issues/2482)
* **engine:** count whole billed days in the overview rate ([#2612](https://github.com/rshade/finfocus/issues/2612)) ([df7fbfc](https://github.com/rshade/finfocus/commit/df7fbfc6c9ff3a875bf64a3227e18d12f9f93088)), refs [#2602](https://github.com/rshade/finfocus/issues/2602)
* **engine:** leave the overview delta empty when an update has no price or actual cost ([#2609](https://github.com/rshade/finfocus/issues/2609)) ([7c155b8](https://github.com/rshade/finfocus/commit/7c155b80eca02373acc90986371d7f1f013ec207))
* **engine:** make cost actual --group-by tag:key=value read the resource's tags ([#2582](https://github.com/rshade/finfocus/issues/2582)) ([812051e](https://github.com/rshade/finfocus/commit/812051e647b10b0c89a36f922c56ef0518b43bfc)), refs [#2536](https://github.com/rshade/finfocus/issues/2536)
* **engine:** report when the old side of a projected change has no price ([#2607](https://github.com/rshade/finfocus/issues/2607)) ([bb983a6](https://github.com/rshade/finfocus/commit/bb983a609ed65e5a6b988f945061c2c2cc1efdcb)), refs [#2604](https://github.com/rshade/finfocus/issues/2604)
* **engine:** settle only costs a plugin marks as billed ([#2599](https://github.com/rshade/finfocus/issues/2599)) ([777cec8](https://github.com/rshade/finfocus/commit/777cec8f452792bba36ffb0f9d5e9d07df735871))
* **lifecycle:** name same-phase support windows and drop the bare currency ([#2593](https://github.com/rshade/finfocus/issues/2593)) ([b9d5428](https://github.com/rshade/finfocus/commit/b9d5428972fd0d77d46b457a7d43d95e6b09974f)), refs [#2559](https://github.com/rshade/finfocus/issues/2559)
* **overview:** price updated and replaced rows after an on-demand preview ([#2583](https://github.com/rshade/finfocus/issues/2583)) ([86974f5](https://github.com/rshade/finfocus/commit/86974f534bb77d3b5ea99fc4d31b40109cdaa3c7)), refs [#2547](https://github.com/rshade/finfocus/issues/2547)
* **overview:** send the resource ARN and mark estimated actual cost ([db88c5f](https://github.com/rshade/finfocus/commit/db88c5f0b9bdbb08de6750ed3da8e2f09ff1db5f)), refs [#2590](https://github.com/rshade/finfocus/issues/2590)
* **recommendations:** keep anomalies out of savings and report overspend ([#2580](https://github.com/rshade/finfocus/issues/2580)) ([6f0e647](https://github.com/rshade/finfocus/commit/6f0e647815593afef2f6c352568e304dbcad9b29))
* **skills:** mark an understated stack total in cost-check ([#2598](https://github.com/rshade/finfocus/issues/2598)) ([0d0b277](https://github.com/rshade/finfocus/commit/0d0b277612d5e9d26473ff225eb8cfb5be728a84))
* **skills:** stop the cost-check hook hiding a real cost increase ([#2606](https://github.com/rshade/finfocus/issues/2606)) ([3bce7ea](https://github.com/rshade/finfocus/commit/3bce7ea37cef750207e1ce1b230247fef3bc2572)), refs [#2603](https://github.com/rshade/finfocus/issues/2603)


### Dependencies

* bump finfocus-spec to v0.8.5 ([#2589](https://github.com/rshade/finfocus/issues/2589)) ([2b88a97](https://github.com/rshade/finfocus/commit/2b88a97e6462e7dba5c94ccbc9dc78fca9d013fc)), refs [#2561](https://github.com/rshade/finfocus/issues/2561)


### Documentation

* **cost:** explain date boundaries and billed days ([#2600](https://github.com/rshade/finfocus/issues/2600)) ([a31f4b3](https://github.com/rshade/finfocus/commit/a31f4b3806442a9b4596ad853576f6bb21034cc3))
* record the current projected and recommendation cache suffixes ([#2551](https://github.com/rshade/finfocus/issues/2551)) ([bd69eca](https://github.com/rshade/finfocus/commit/bd69ecad9b7ecc6de3c376ef8275a90f708cb328))
* rewrite the Business Value page around what FinFocus does ([#2588](https://github.com/rshade/finfocus/issues/2588)) ([7525b11](https://github.com/rshade/finfocus/commit/7525b11ce92f30ac2f4f841669b1d901cb8c19eb))
* **roadmap:** [#2536](https://github.com/rshade/finfocus/issues/2536) is now in the v0.5.17 milestone ([#2556](https://github.com/rshade/finfocus/issues/2556)) ([b8877ea](https://github.com/rshade/finfocus/commit/b8877ea9dd379f88002b4cf6e097034ee7e11840))
* **roadmap:** sync after the v0.5.16 release ([#2555](https://github.com/rshade/finfocus/issues/2555)) ([59335ae](https://github.com/rshade/finfocus/commit/59335aebd709904d5f9cc64c02398bdd5b18691f))
* **roadmap:** sync the v0.5.17 bug-fix run ([#2597](https://github.com/rshade/finfocus/issues/2597)) ([812681b](https://github.com/rshade/finfocus/commit/812681bb899a8c302dc56b1619490c9117a3535a))
* **roadmap:** sync with the v0.5.17 to v0.5.20 issues ([#2579](https://github.com/rshade/finfocus/issues/2579)) ([fc2328d](https://github.com/rshade/finfocus/commit/fc2328d8c0f0b8d6d1b24e68bfb3d1edf13eb95c))
* **roadmap:** target finfocus-spec v0.8.5 and record four closed issues ([#2587](https://github.com/rshade/finfocus/issues/2587)) ([085b59b](https://github.com/rshade/finfocus/commit/085b59bef9522dd059d0a370076ffe6123d6f2bf))

## [0.5.16](https://github.com/rshade/finfocus/compare/v0.5.15...v0.5.16) (2026-12-17)


### Added

* **anomalies:** show plugin-reported anomalies in cost anomalies ([#2537](https://github.com/rshade/finfocus/issues/2537)) ([1c0f098](https://github.com/rshade/finfocus/commit/1c0f0983ef140fb3fbd6ef2f5a20624cdd2ce59c)), refs [#2379](https://github.com/rshade/finfocus/issues/2379)
* **engine:** include before-side sustainability in projected diff JSON ([#2516](https://github.com/rshade/finfocus/issues/2516)) ([136983e](https://github.com/rshade/finfocus/commit/136983e53048fbf9d2d667e00ad574513b544d2c))
* **engine:** project an unchanged resource from its bill, not list price ([#2539](https://github.com/rshade/finfocus/issues/2539)) ([0286923](https://github.com/rshade/finfocus/commit/02869233d7e7087a6a651adca1b2fca3d6e4ed49))
* **ingest:** keep cloud id and ARN on Pulumi plan rows ([#2528](https://github.com/rshade/finfocus/issues/2528)) ([5e55af8](https://github.com/rshade/finfocus/commit/5e55af858b6a5dd4d374906b32b182f0fe5060b2))
* **lifecycle:** show support-lifecycle price jumps ([#2540](https://github.com/rshade/finfocus/issues/2540)) ([6529a54](https://github.com/rshade/finfocus/commit/6529a54648302a1432bb5516f59e43283e5af5eb))
* **overview:** say why a resource has no projected price ([#2532](https://github.com/rshade/finfocus/issues/2532)) ([e370940](https://github.com/rshade/finfocus/commit/e370940d90b444f381503f1e184737e7eb3afc06)), refs [#2453](https://github.com/rshade/finfocus/issues/2453)
* **recommendations:** locate recommendations and ship an implement playbook ([#2530](https://github.com/rshade/finfocus/issues/2530)) ([158e670](https://github.com/rshade/finfocus/commit/158e6707c079203dd7acca00684e0de82140b02b))
* **tui:** align TUI and web UI colours with the FinFocus brand palette ([#2504](https://github.com/rshade/finfocus/issues/2504)) ([30c158e](https://github.com/rshade/finfocus/commit/30c158e33359117418aee1bc53a18e8c9ce6c4dc))
* **webui:** group the Overview budget health panel by scope kind ([#2524](https://github.com/rshade/finfocus/issues/2524)) ([ddfb4d8](https://github.com/rshade/finfocus/commit/ddfb4d83ed1d6287142ae14fdbac7f900c49c954))
* **webui:** make the unpriced link easier to find and return to ([#2542](https://github.com/rshade/finfocus/issues/2542)) ([4953e75](https://github.com/rshade/finfocus/commit/4953e756b61fd4aad60bde8b8ca59fe884bc786a)), refs [#2533](https://github.com/rshade/finfocus/issues/2533)
* **webui:** name the active stack once, in the selected tab ([#2515](https://github.com/rshade/finfocus/issues/2515)) ([77c8557](https://github.com/rshade/finfocus/commit/77c8557da599a30bc7a7da0225ba92b1af819c04))
* **webui:** polish the vendor anomalies layout in the Anomalies view ([#2546](https://github.com/rshade/finfocus/issues/2546)) ([cddf31d](https://github.com/rshade/finfocus/commit/cddf31d12c5cfeed8f4f0c9f22257b591a071b00)), refs [#2538](https://github.com/rshade/finfocus/issues/2538)
* **webui:** show support transitions in detail and their own forecast section ([#2544](https://github.com/rshade/finfocus/issues/2544)) ([33b6a73](https://github.com/rshade/finfocus/commit/33b6a739ab31bede4e25d43bc86ba2f4b6408576))


### Fixed

* **budgets:** ask plugins for budget status ([#2499](https://github.com/rshade/finfocus/issues/2499)) ([94dd1cd](https://github.com/rshade/finfocus/commit/94dd1cd20d0a65735502c26e42202af4397e9fee))
* **engine:** read aws-native list tags in budgets, filters and history ([#2525](https://github.com/rshade/finfocus/issues/2525)) ([e790001](https://github.com/rshade/finfocus/commit/e790001c9b3f73814d1ae158c8382c19105b8384))
* **overview:** keep unpriced reasons complete and consistent ([#2534](https://github.com/rshade/finfocus/issues/2534)) ([658a93d](https://github.com/rshade/finfocus/commit/658a93d3201fe89a5365ee22b1836c7f3e160bdb))
* **recommendations:** drop Pulumi's unknown placeholder from target tags ([#2500](https://github.com/rshade/finfocus/issues/2500)) ([6da9157](https://github.com/rshade/finfocus/commit/6da9157f7ebb12d8e17ddd03ec91b9f5860f815d))
* **webui:** wait for stack data before failing a forecast ([#2518](https://github.com/rshade/finfocus/issues/2518)) ([73cfbe5](https://github.com/rshade/finfocus/commit/73cfbe559c6996738bba210f5e73107ae1f448ad))


### Dependencies

* bump finfocus-spec to v0.8.1 ([#2531](https://github.com/rshade/finfocus/issues/2531)) ([2760458](https://github.com/rshade/finfocus/commit/2760458cc5bb974c83943749ce680d4c30369282))
* bump finfocus-spec to v0.8.2 ([#2541](https://github.com/rshade/finfocus/issues/2541)) ([9f2194f](https://github.com/rshade/finfocus/commit/9f2194fdd15c3cd84118a87f5fb604295802ff3b))
* update go dependencies ([#2488](https://github.com/rshade/finfocus/issues/2488)) ([a3bebe2](https://github.com/rshade/finfocus/commit/a3bebe2d31ef8424e47ff0cb306dbe48c3a3b68b))
* update go dependencies ([#2493](https://github.com/rshade/finfocus/issues/2493)) ([e895b6f](https://github.com/rshade/finfocus/commit/e895b6f2ef07023e1ce0726642ecbe62f116b60a))
* update module github.com/bits-and-blooms/bitset to v1.30.0 ([#2495](https://github.com/rshade/finfocus/issues/2495)) ([594b78e](https://github.com/rshade/finfocus/commit/594b78e65f0720672799b2e442d62a248369c767))


### Documentation

* **carbon:** record the carbon plugin's purpose and gaps ([#2514](https://github.com/rshade/finfocus/issues/2514)) ([8bcbfaf](https://github.com/rshade/finfocus/commit/8bcbfaf90e974a13e9c60ef50b523262b28f12c4))
* **mcp:** list all 25 tools and add setup for more MCP clients ([#2517](https://github.com/rshade/finfocus/issues/2517)) ([8285fb1](https://github.com/rshade/finfocus/commit/8285fb160c2a1049a69ce7c149fd3c5406455072))
* **mcp:** map forecast_costs to cost forecast and correct the confirmation note ([#2523](https://github.com/rshade/finfocus/issues/2523)) ([4e4dcca](https://github.com/rshade/finfocus/commit/4e4dccaf5988049c9ee25c1cb45741b87ef2d2f7))
* **roadmap:** replace cost-policy linting with policy results next to cost ([#2507](https://github.com/rshade/finfocus/issues/2507)) ([f8e9938](https://github.com/rshade/finfocus/commit/f8e99381e1d72d62efaca7ab11a323cbe704ee52))
* **skills:** add an OpenSpec config template to finfocus-plugin-dev ([#2545](https://github.com/rshade/finfocus/issues/2545)) ([d764751](https://github.com/rshade/finfocus/commit/d7647516f611d9cfb97e1a8d36ac3eacbf0d6a83))
* **skills:** add planning and verification rules to finfocus-plugin-dev ([#2543](https://github.com/rshade/finfocus/issues/2543)) ([13947b4](https://github.com/rshade/finfocus/commit/13947b43b077e9823456cd325c5568ec32b520cf))

## [0.5.15](https://github.com/rshade/finfocus/compare/v0.5.14...v0.5.15) (2026-12-09)


### Fixed

* **analyzer:** price AWS resources in the region their provider configures ([#2468](https://github.com/rshade/finfocus/issues/2468)) ([bc7b464](https://github.com/rshade/finfocus/commit/bc7b464ae670cea2b98d512f649e25ff9f1d9e7c))
* **cli:** a plugin without resolve_resource_types no longer hides one that has it ([#2478](https://github.com/rshade/finfocus/issues/2478)) ([988e50f](https://github.com/rshade/finfocus/commit/988e50f2f0478f125439b89167142c9b0fa49162)), closes [#2469](https://github.com/rshade/finfocus/issues/2469)
* **cli:** explain an unpriced cost estimate and resolve its region ([#2467](https://github.com/rshade/finfocus/issues/2467)) ([6817f4e](https://github.com/rshade/finfocus/commit/6817f4e19b09a5fae10c9406be8caba66aeaadb7))
* **cli:** hint at finfocus setup when no plugins are installed ([#2472](https://github.com/rshade/finfocus/issues/2472)) ([9566443](https://github.com/rshade/finfocus/commit/95664433fe8fd80539817803f3b19a3cdfb051bb))
* **engine:** resolve cross-resource references against the whole plan on every surface ([#2461](https://github.com/rshade/finfocus/issues/2461)) ([cb985cf](https://github.com/rshade/finfocus/commit/cb985cf68b0c4ed195e34a7a6b9e55d1187043d4))
* **webui:** add framing and nosniff headers and stop listing static directories ([#2460](https://github.com/rshade/finfocus/issues/2460)) ([42a426c](https://github.com/rshade/finfocus/commit/42a426c5ab81afb1f8584b3d01f35f7dc75543dd))
* **webui:** join running plugin operations on shutdown ([e08747d](https://github.com/rshade/finfocus/commit/e08747d5a0f89a14f5c203467534bce4aa67bc02)), closes [#2294](https://github.com/rshade/finfocus/issues/2294)


### Documentation

* describe the pages that search results already show ([#2457](https://github.com/rshade/finfocus/issues/2457)) ([11d78d8](https://github.com/rshade/finfocus/commit/11d78d8ee74dc21ff8a46893afc580062d8f5639))
* **plugins:** say which commands read the plugin manifest ([#2470](https://github.com/rshade/finfocus/issues/2470)) ([a05d464](https://github.com/rshade/finfocus/commit/a05d464663e9c4f0964114583173c590ac7c2b6e))
* **release:** link the finfocus.dev docs from every release ([#2464](https://github.com/rshade/finfocus/issues/2464)) ([e17ffea](https://github.com/rshade/finfocus/commit/e17ffeabe9a68b3deca150bb36458982901a219c))
* **roadmap:** realign milestones after v0.5.14 ([#2458](https://github.com/rshade/finfocus/issues/2458)) ([b349fc4](https://github.com/rshade/finfocus/commit/b349fc408542c0e8f5cd67872f28dd5ae10dba26))
* **roadmap:** sync after the v0.5.15 stack ([#2466](https://github.com/rshade/finfocus/issues/2466)) ([7d351a3](https://github.com/rshade/finfocus/commit/7d351a376f080ec469da53ddc9c4bcb91e7b3bec))

## [0.5.14](https://github.com/rshade/finfocus/compare/v0.5.13...v0.5.14) (2026-12-08)


### Added

* **webui:** explain a missing Declared at row ([#2451](https://github.com/rshade/finfocus/issues/2451)) ([1e3b092](https://github.com/rshade/finfocus/commit/1e3b0921ca1a4da93ec2c4fd59b49547efa74eb7))


### Fixed

* **cli:** price Pulumi HCL stacks that emit Terraform-bridged type tokens ([#2455](https://github.com/rshade/finfocus/issues/2455)) ([945bb3b](https://github.com/rshade/finfocus/commit/945bb3b4ffc16b55a27cb7b40a9cb02e76fbc23c))

## [0.5.13](https://github.com/rshade/finfocus/compare/v0.5.12...v0.5.13) (2026-12-07)


### Added

* **overview:** show scoped config budgets and honor --budget-scope ([#2377](https://github.com/rshade/finfocus/issues/2377)) ([fc8e078](https://github.com/rshade/finfocus/commit/fc8e0785cfc4732638c89870d4a168f725f13126))
* **webui:** move Plugins, Config, and Logs into a header Settings menu ([#2365](https://github.com/rshade/finfocus/issues/2365)) ([de68b61](https://github.com/rshade/finfocus/commit/de68b61a0680998730d9666136cb2c496371c40c))


### Fixed

* **cli:** honor --project-dir when pushing stack costs ([#2401](https://github.com/rshade/finfocus/issues/2401)) ([792d725](https://github.com/rshade/finfocus/commit/792d7254c5bfce569b18b6fd97433f28bc8b4d35))
* **config:** mask plugin settings until a descriptor is recorded ([#2409](https://github.com/rshade/finfocus/issues/2409)) ([5e98b1c](https://github.com/rshade/finfocus/commit/5e98b1cbb075c5639338fcd804b28afadb0d2a85))
* **config:** treat hyphenated credential names such as api-key as credentials ([#2369](https://github.com/rshade/finfocus/issues/2369)) ([3e35721](https://github.com/rshade/finfocus/commit/3e35721d108266d070e4b860691eeaf04948ec59)), closes [#2337](https://github.com/rshade/finfocus/issues/2337)
* **engine:** group actual costs only when listing them ([#2406](https://github.com/rshade/finfocus/issues/2406)) ([792ada8](https://github.com/rshade/finfocus/commit/792ada8d9a225c3c57b62fcbcfc70d5dcee1d3c9))
* **engine:** prefer billed actual cost over an estimate ([#2417](https://github.com/rshade/finfocus/issues/2417)) ([a059cdb](https://github.com/rshade/finfocus/commit/a059cdb6bdffe9b460231d9ad1d1a48172307202))
* **engine:** price state-based actual estimates from the projected monthly cost ([#2394](https://github.com/rshade/finfocus/issues/2394)) ([cdea54a](https://github.com/rshade/finfocus/commit/cdea54ab2a163b834acc1610e4513e4e6e99541b))
* **engine:** project actual monthly costs from exact elapsed hours ([#2400](https://github.com/rshade/finfocus/issues/2400)) ([d473c50](https://github.com/rshade/finfocus/commit/d473c507f775abeaa621991ab199c2a356d90a9e))
* **history:** price collected checkpoints through the shared stack loader ([#2376](https://github.com/rshade/finfocus/issues/2376)) ([ad54252](https://github.com/rshade/finfocus/commit/ad54252b292af8989c169bb021871ddcc2496130))
* **overview:** count a resource's priced side when its other cost lookup fails ([#2399](https://github.com/rshade/finfocus/issues/2399)) ([4617764](https://github.com/rshade/finfocus/commit/461776403087c702c043385bf271ca5db7d65ea5)), closes [#2346](https://github.com/rshade/finfocus/issues/2346)
* **overview:** hide a delta that mixes config and env regions ([#2410](https://github.com/rshade/finfocus/issues/2410)) ([b0f7404](https://github.com/rshade/finfocus/commit/b0f740478aabfb418de5e17696b21ac1f33cedb6))
* **stackload:** fall back to the stack's aws:region for AWS resources with no region ([#2403](https://github.com/rshade/finfocus/issues/2403)) ([89aa727](https://github.com/rshade/finfocus/commit/89aa72704c41c98ce763549a23d70163e28c891f)), closes [#2190](https://github.com/rshade/finfocus/issues/2190)
* **webui:** end the dashboard on a second interrupt and cancel every stack before joining ([#2374](https://github.com/rshade/finfocus/issues/2374)) ([57505cc](https://github.com/rshade/finfocus/commit/57505ccf67440d3fa181964d30078f08f5eff1d4)), closes [#2297](https://github.com/rshade/finfocus/issues/2297)
* **webui:** keep hidden table text from widening the page on narrow screens ([#2372](https://github.com/rshade/finfocus/issues/2372)) ([9856f81](https://github.com/rshade/finfocus/commit/9856f8167922ad04f8799994a72d3794cef77b36))
* **webui:** keep the phone header to two rows on a settings page ([#2368](https://github.com/rshade/finfocus/issues/2368)) ([89c99e1](https://github.com/rshade/finfocus/commit/89c99e10916485ba64817bde81a9aa2f7d1e9f10)), closes [#2284](https://github.com/rshade/finfocus/issues/2284)
* **webui:** release event streams in hidden dashboard tabs ([#2404](https://github.com/rshade/finfocus/issues/2404)) ([688037c](https://github.com/rshade/finfocus/commit/688037cafeac4ead712e99b268c8d7e8654f15b7)), closes [#2293](https://github.com/rshade/finfocus/issues/2293)


### Dependencies

* bump finfocus-spec to v0.8.0 ([f695b2b](https://github.com/rshade/finfocus/commit/f695b2bc2de05b9b94b527e8327af055a5b94f00))
* update go dependencies ([#2430](https://github.com/rshade/finfocus/issues/2430)) ([b32204b](https://github.com/rshade/finfocus/commit/b32204b0374072b98bb2ed79c22af09ffc7bb43b))
* **vscode:** drop minimatch below 11 from test tooling ([#2407](https://github.com/rshade/finfocus/issues/2407)) ([532c642](https://github.com/rshade/finfocus/commit/532c6423d7a21d04c3f803ab4efd92cee2bdbd96)), closes [#2342](https://github.com/rshade/finfocus/issues/2342)


### Documentation

* **pluginupgrade:** mark actual-cost provenance optional in the v0.7.13 hop ([b1ff2f8](https://github.com/rshade/finfocus/commit/b1ff2f81230f8f151a8c3564f0df938672ac63dc))
* **roadmap:** describe the ITAM plan as generic plugin capabilities ([#2398](https://github.com/rshade/finfocus/issues/2398)) ([43a3281](https://github.com/rshade/finfocus/commit/43a328166146b38951f312010bfe94c04270013d))
* **roadmap:** sync for the v0.5.13 bug-fix run and add ITAM and Flexera plans ([#2397](https://github.com/rshade/finfocus/issues/2397)) ([a07a2d7](https://github.com/rshade/finfocus/commit/a07a2d78564130912134c0d1f1e36197b26c7368))
* say how FinFocus relates to your FinOps tools ([#2408](https://github.com/rshade/finfocus/issues/2408)) ([350595f](https://github.com/rshade/finfocus/commit/350595f5172637b3a137a526065e936bd9ca60fe))
* say the Action also shows plugin budgets ([#2413](https://github.com/rshade/finfocus/issues/2413)) ([f60c148](https://github.com/rshade/finfocus/commit/f60c1483f92e79283030863d530b36b4f13f44f0))

## [0.5.12](https://github.com/rshade/finfocus/compare/v0.5.11...v0.5.12) (2026-12-02)


### Added

* **cli:** publish deployed stack costs to Pulumi Cloud with cost push ([#2360](https://github.com/rshade/finfocus/issues/2360)) ([fcec302](https://github.com/rshade/finfocus/commit/fcec302c29fd6261e2b82e75335946732c6d300f)), closes [#2357](https://github.com/rshade/finfocus/issues/2357)
* **webui:** polish the Overview Pulumi Cloud push controls ([#2364](https://github.com/rshade/finfocus/issues/2364)) ([732f838](https://github.com/rshade/finfocus/commit/732f838650faa4da4407c620b2d0594afe55ded5))


### Fixed

* **recommendations:** keep an explicit --sort order in the table ([f05c8f1](https://github.com/rshade/finfocus/commit/f05c8f1115cb287a79bfc64c0ab261e1552a74d5)), closes [#2340](https://github.com/rshade/finfocus/issues/2340)
* **recommendations:** order recommendations deterministically ([511200e](https://github.com/rshade/finfocus/commit/511200e339283db7467b8e0106bbd6c185188006)), closes [#2340](https://github.com/rshade/finfocus/issues/2340)
* **registry:** list cloudzero budgets and recommendations ([#2354](https://github.com/rshade/finfocus/issues/2354)) ([a193805](https://github.com/rshade/finfocus/commit/a193805928cde3eedb3f1af35637b8bbf10b6e78))


### Documentation

* **aws-public:** document v0.3.0 pricing and the aws-public name ([#2352](https://github.com/rshade/finfocus/issues/2352)) ([1ad13cf](https://github.com/rshade/finfocus/commit/1ad13cffe67275ec15eab2b391644a427fa57c22))
* **cloudzero:** document budgets and recommendations ([#2351](https://github.com/rshade/finfocus/issues/2351)) ([c631853](https://github.com/rshade/finfocus/commit/c63185318395ba18f8aa481704b32600a2a187d4))
* drop an unconfirmed reason for keeping the jev entry ([96097ab](https://github.com/rshade/finfocus/commit/96097ab0b8b5d7c2003d72f85577195e7c9b7181))
* install carbon, scorer and azure-public from the catalog ([f933884](https://github.com/rshade/finfocus/commit/f933884ce52223e1d4ebf6b2ececad8d9e51b4f7))
* **web-ui:** document custom plugin registries on the Plugins page ([#2353](https://github.com/rshade/finfocus/issues/2353)) ([ac546ed](https://github.com/rshade/finfocus/commit/ac546edba13a48332ec21a917f7711fc3b4185ff))

## [0.5.11](https://github.com/rshade/finfocus/compare/v0.5.10...v0.5.11) (2026-12-01)


### Added

* **estimate:** show pricing inputs first in What-If ([#2288](https://github.com/rshade/finfocus/issues/2288)) ([088f547](https://github.com/rshade/finfocus/commit/088f547724adaac6a5e1565d926345c0a33da950))
* **pluginhost:** pool opted-in plugins and pass per-request credentials ([#2291](https://github.com/rshade/finfocus/issues/2291)) ([6a48675](https://github.com/rshade/finfocus/commit/6a486757a6c655c774761050881fbb26f38a3570))
* **router:** match plugins by install name, catalog alias, or reported name ([#2287](https://github.com/rshade/finfocus/issues/2287)) ([a9ce486](https://github.com/rshade/finfocus/commit/a9ce48684539121b9b096a61e34f3bc43fbf1a0f))
* **webui:** add a Cluster view for cost cluster allocation ([#2285](https://github.com/rshade/finfocus/issues/2285)) ([a008af0](https://github.com/rshade/finfocus/commit/a008af08a95ac81867f72f39fd8be5720fac021f))


### Fixed

* **budget:** allocate cost to tag budgets ([#2331](https://github.com/rshade/finfocus/issues/2331)) ([18ab757](https://github.com/rshade/finfocus/commit/18ab7572d36b605339c05964413f5142d7577b8a))
* **budget:** compare budgets with month-to-date spend or the monthly estimate ([#2317](https://github.com/rshade/finfocus/issues/2317)) ([c2f6084](https://github.com/rshade/finfocus/commit/c2f6084d06b30c798baa538db6361ae45d77c649))
* **budget:** let scoped budgets warn on exit_code 0 like the global one ([#2324](https://github.com/rshade/finfocus/issues/2324)) ([fd79882](https://github.com/rshade/finfocus/commit/fd7988224f0671b6799fd4bedd7fca6fd291dd92))
* check overlay aliases and batch verdicts per install ([#2301](https://github.com/rshade/finfocus/issues/2301)) ([976e5a6](https://github.com/rshade/finfocus/commit/976e5a681f2b91ce192f22f05297a85c135912cc))
* **config:** apply environment overrides after the project config merge ([#2328](https://github.com/rshade/finfocus/issues/2328)) ([d5eee31](https://github.com/rshade/finfocus/commit/d5eee319e05bea01dea0c2fc5f719675adcd5109))
* **config:** file FINFOCUS_PLUGIN_* overrides under hyphenated plugin names ([#2307](https://github.com/rshade/finfocus/issues/2307)) ([1598ce2](https://github.com/rshade/finfocus/commit/1598ce2d212e930eb659b7ce8faee1ea8cc036d8))
* **config:** warn about plugin settings that match no plugin ([#2333](https://github.com/rshade/finfocus/issues/2333)) ([846b474](https://github.com/rshade/finfocus/commit/846b4749ea6ead4a256487dd09fac54dc2311c49))
* **docker:** stamp the release version into the container image ([#2327](https://github.com/rshade/finfocus/issues/2327)) ([68fbdf6](https://github.com/rshade/finfocus/commit/68fbdf623148627dbaecfec9df61f655d5ec45bd))
* **engine:** show n/a overview totals when nothing is priced ([#2311](https://github.com/rshade/finfocus/issues/2311)) ([40b74c0](https://github.com/rshade/finfocus/commit/40b74c0a57b431e5f1c332a31384f9d8f46c4223))
* **ingest:** deep-merge nested properties so output-only fields survive ([#2329](https://github.com/rshade/finfocus/issues/2329)) ([3892e7a](https://github.com/rshade/finfocus/commit/3892e7aeea17a23f4b46894499407c6f45d23ed5))
* **registry:** install plugin versions atomically ([#2316](https://github.com/rshade/finfocus/issues/2316)) ([55153cd](https://github.com/rshade/finfocus/commit/55153cdb041382e275eb7ee563c8be524aa43902))
* **router,engine:** keep two installs that report one plugin name apart ([#2306](https://github.com/rshade/finfocus/issues/2306)) ([916b514](https://github.com/rshade/finfocus/commit/916b5146f7f16add4d70309776e8fba64a411f4a))
* **router:** let a plugin with patterns keep automatic provider matches ([#2322](https://github.com/rshade/finfocus/issues/2322)) ([b5c4f15](https://github.com/rshade/finfocus/commit/b5c4f15c4a427888995a2832e610aa7687d348c7))
* **vscode:** confirm a stop on two empty listings and ignore reused Windows pids ([#2330](https://github.com/rshade/finfocus/issues/2330)) ([65e43b6](https://github.com/rshade/finfocus/commit/65e43b619b74d0ccb2efd7c1061359fed5f7dd2c))
* **vscode:** require finfocus 0.5.10 ([#2302](https://github.com/rshade/finfocus/issues/2302)) ([3110b69](https://github.com/rshade/finfocus/commit/3110b69f542bd7ec8c943cfc000a61fae14b7d47))
* **webui:** open the dashboard from links on other sites ([#2334](https://github.com/rshade/finfocus/issues/2334)) ([759fe37](https://github.com/rshade/finfocus/commit/759fe37cc6b36a93b931b1fba1869734ba1cd29d))


### Documentation

* **budgets:** rename Tag Budgets to Budgets by Tag ([#2343](https://github.com/rshade/finfocus/issues/2343)) ([317a925](https://github.com/rshade/finfocus/commit/317a92534537085dd3e33bd54b00b581c8dabec1))
* install from finfocus.dev/install.sh ([#2326](https://github.com/rshade/finfocus/issues/2326)) ([9497e10](https://github.com/rshade/finfocus/commit/9497e102dce502576ed894b704142d570527b91b))
* stop publishing the internal documentation plan ([#2323](https://github.com/rshade/finfocus/issues/2323)) ([a6f22b6](https://github.com/rshade/finfocus/commit/a6f22b638ab02fadc627c895ff84dc346932547c))

## [0.5.10](https://github.com/rshade/finfocus/compare/v0.5.9...v0.5.10) (2026-11-20)


### Added

* **engine:** batch actual cost on every actual-cost path ([088ab95](https://github.com/rshade/finfocus/commit/088ab95950a4cc0b4f79ac36bdfa2c28dc2dadf3))
* **notification:** add PagerDuty budget alerts ([#2270](https://github.com/rshade/finfocus/issues/2270)) ([7701746](https://github.com/rshade/finfocus/commit/7701746404d41e66bfd3cf09f87ddd8cf0726679))
* **notification:** send budget alerts by SMTP email ([#2268](https://github.com/rshade/finfocus/issues/2268)) ([c9b24e0](https://github.com/rshade/finfocus/commit/c9b24e0b1764af9fc5c30a160a9d794df1ab5b65))
* **registry:** add custom plugin sources ([#2272](https://github.com/rshade/finfocus/issues/2272)) ([c6a887e](https://github.com/rshade/finfocus/commit/c6a887ec2af6ecc0c4fb4782265f2958fc0a82af))
* **registry:** require checksums.txt when FINFOCUS_SECURE_PLUGINS is on ([#2261](https://github.com/rshade/finfocus/issues/2261)) ([d603276](https://github.com/rshade/finfocus/commit/d603276b1340a60344128886cd052df8e704ac45))
* **tui:** add interactive cost history ([#2263](https://github.com/rshade/finfocus/issues/2263)) ([ad0c4b6](https://github.com/rshade/finfocus/commit/ad0c4b6b209abd2d32bd0620c59045ae490babca))
* **vscode:** add cost extension with result cache and incomplete marker ([#2244](https://github.com/rshade/finfocus/issues/2244)) ([70b4fd9](https://github.com/rshade/finfocus/commit/70b4fd937292c469e480c0372f7a9273d09defca))
* **web:** add interactive cost history controls ([#2266](https://github.com/rshade/finfocus/issues/2266)) ([419be8d](https://github.com/rshade/finfocus/commit/419be8d197f32ccfc3cab3004caaea748ea41e47))
* **web:** polish custom registry confirmation ([#2276](https://github.com/rshade/finfocus/issues/2276)) ([a5387d2](https://github.com/rshade/finfocus/commit/a5387d220b32ae94bd643d19c247a13eaba02d8f))
* **webui:** expose cost cluster allocation through a web API hook ([#2279](https://github.com/rshade/finfocus/issues/2279)) ([7935bd3](https://github.com/rshade/finfocus/commit/7935bd3523e7bd5e979810c506282dfe32cdb7ae))


### Fixed

* **conformance:** probe with the plugin's own resource instead of AWS ([#2255](https://github.com/rshade/finfocus/issues/2255)) ([52613ab](https://github.com/rshade/finfocus/commit/52613ab0ebd514915764326746073a8b37bec3c6))
* **engine:** send attributes on GetRecommendations target resources ([#2282](https://github.com/rshade/finfocus/issues/2282)) ([d2ddf6c](https://github.com/rshade/finfocus/commit/d2ddf6c18fdd92b3b56847b17aa97a4bc192ee31)), closes [#2281](https://github.com/rshade/finfocus/issues/2281)


### Dependencies

* update go dependencies ([#2251](https://github.com/rshade/finfocus/issues/2251)) ([e3e81c0](https://github.com/rshade/finfocus/commit/e3e81c00091400e9e7b1ec073314095cebd381c5))


### Documentation

* correct cost history file paths ([9a5adee](https://github.com/rshade/finfocus/commit/9a5adee7bf21488e640cf604eba66279121cd26d)), closes [#2196](https://github.com/rshade/finfocus/issues/2196)
* correct cost history file paths ([#2233](https://github.com/rshade/finfocus/issues/2233)) ([9a5adee](https://github.com/rshade/finfocus/commit/9a5adee7bf21488e640cf604eba66279121cd26d))
* correct stale Docker, Vantage, and install facts ([ae7abb6](https://github.com/rshade/finfocus/commit/ae7abb6f5a5e5d5dd1a7b407a90c451049278afc)), closes [#2217](https://github.com/rshade/finfocus/issues/2217)
* correct stale Docker, Vantage, and install facts ([#2236](https://github.com/rshade/finfocus/issues/2236)) ([ae7abb6](https://github.com/rshade/finfocus/commit/ae7abb6f5a5e5d5dd1a7b407a90c451049278afc))
* **plugins:** update the cloudzero page for v0.1.1 ([#2259](https://github.com/rshade/finfocus/issues/2259)) ([5a1ae41](https://github.com/rshade/finfocus/commit/5a1ae41cadb6738bf9abbe727af332fc6fa69516))
* record why Google.WordList stays off ([#2256](https://github.com/rshade/finfocus/issues/2256)) ([c4caeb8](https://github.com/rshade/finfocus/commit/c4caeb84e9ab866f70a92dc46234494c73ba0cb0)), closes [#2224](https://github.com/rshade/finfocus/issues/2224)
* satisfy Google.Contractions and re-enable it ([c6ea737](https://github.com/rshade/finfocus/commit/c6ea73722913eb262ea5bc957725e767d931fc23)), closes [#2225](https://github.com/rshade/finfocus/issues/2225)
* satisfy Google.Contractions and re-enable it ([#2262](https://github.com/rshade/finfocus/issues/2262)) ([c6ea737](https://github.com/rshade/finfocus/commit/c6ea73722913eb262ea5bc957725e767d931fc23))
* satisfy Google.EmDash and re-enable it ([4c78e5e](https://github.com/rshade/finfocus/commit/4c78e5e2e16ebf222d50a525e80b600d1dfdebcc)), closes [#2220](https://github.com/rshade/finfocus/issues/2220)
* satisfy Google.EmDash and re-enable it ([#2241](https://github.com/rshade/finfocus/issues/2241)) ([4c78e5e](https://github.com/rshade/finfocus/commit/4c78e5e2e16ebf222d50a525e80b600d1dfdebcc))
* satisfy Google.FirstPerson and re-enable it ([e36490c](https://github.com/rshade/finfocus/commit/e36490c458c1f69f8a5611e5b6d38053c655a291)), closes [#2222](https://github.com/rshade/finfocus/issues/2222)
* satisfy Google.FirstPerson and re-enable it ([#2248](https://github.com/rshade/finfocus/issues/2248)) ([e36490c](https://github.com/rshade/finfocus/commit/e36490c458c1f69f8a5611e5b6d38053c655a291))
* satisfy Google.OxfordComma and re-enable it ([7679e7d](https://github.com/rshade/finfocus/commit/7679e7dbf1c30bfdb6ce9a0def6cefbd4077703f)), closes [#2221](https://github.com/rshade/finfocus/issues/2221)
* satisfy Google.OxfordComma and re-enable it ([#2243](https://github.com/rshade/finfocus/issues/2243)) ([7679e7d](https://github.com/rshade/finfocus/commit/7679e7dbf1c30bfdb6ce9a0def6cefbd4077703f))
* satisfy Google.Quotes and re-enable it ([772331a](https://github.com/rshade/finfocus/commit/772331a1b5edaf2a6b5fcae0b3d3ead84848cf3c)), closes [#2219](https://github.com/rshade/finfocus/issues/2219)
* satisfy Google.Quotes and re-enable it ([#2239](https://github.com/rshade/finfocus/issues/2239)) ([772331a](https://github.com/rshade/finfocus/commit/772331a1b5edaf2a6b5fcae0b3d3ead84848cf3c))
* satisfy Google.Semicolons and re-enable it ([e770384](https://github.com/rshade/finfocus/commit/e770384c3aceaa00212bfd205fc5fe26f0ba3d65)), closes [#2223](https://github.com/rshade/finfocus/issues/2223)
* satisfy Google.Semicolons and re-enable it ([#2254](https://github.com/rshade/finfocus/issues/2254)) ([e770384](https://github.com/rshade/finfocus/commit/e770384c3aceaa00212bfd205fc5fe26f0ba3d65))
* satisfy Google.Timeless and re-enable it ([c91883a](https://github.com/rshade/finfocus/commit/c91883af4acec0f2842c42c6e6974a6f0e5e876f)), closes [#2217](https://github.com/rshade/finfocus/issues/2217)
* satisfy Google.Timeless and re-enable it ([#2215](https://github.com/rshade/finfocus/issues/2215)) ([c91883a](https://github.com/rshade/finfocus/commit/c91883af4acec0f2842c42c6e6974a6f0e5e876f))
* satisfy Google.Units and re-enable it ([139600a](https://github.com/rshade/finfocus/commit/139600a20fda024c74db360233ab704778edc265)), closes [#2218](https://github.com/rshade/finfocus/issues/2218)
* satisfy Google.Units and re-enable it ([#2235](https://github.com/rshade/finfocus/issues/2235)) ([139600a](https://github.com/rshade/finfocus/commit/139600a20fda024c74db360233ab704778edc265))

## [0.5.9](https://github.com/rshade/finfocus/compare/v0.5.8...v0.5.9) (2026-11-19)


### Added

* **docs:** generate the CLI reference from the cobra command tree ([#2214](https://github.com/rshade/finfocus/issues/2214)) ([a77928f](https://github.com/rshade/finfocus/commit/a77928ffe54d9e78e23cf6673b9f32b4336b7e93)), closes [#2196](https://github.com/rshade/finfocus/issues/2196)
* **registry:** add cloudzero plugin ([#2200](https://github.com/rshade/finfocus/issues/2200)) ([ee0a70e](https://github.com/rshade/finfocus/commit/ee0a70ee9ed9f9dc43fbdcbe5a053ce73842585f))
* **registry:** add prometheus plugin ([#2205](https://github.com/rshade/finfocus/issues/2205)) ([9c97f88](https://github.com/rshade/finfocus/commit/9c97f88019a05193beddbf9c43d525396b5fd657))
* **skills:** run the cost check automatically when infrastructure code changes ([#2182](https://github.com/rshade/finfocus/issues/2182)) ([fe479fc](https://github.com/rshade/finfocus/commit/fe479fcbb6d624db9c824da82e842be25dd8a1e0))
* **web:** share plugin processes across stacks whose plugin environment matches ([#2165](https://github.com/rshade/finfocus/issues/2165)) ([be3016b](https://github.com/rshade/finfocus/commit/be3016b98377eaee4c29008bb64502476465c822))


### Fixed

* **deps:** update dependency @astrojs/starlight to ^0.43.0 ([#2180](https://github.com/rshade/finfocus/issues/2180)) ([a3d8d71](https://github.com/rshade/finfocus/commit/a3d8d71402c41d19556296b03dbe6aa450cf477e))
* **engine:** format the actual cost note in one time zone ([#2170](https://github.com/rshade/finfocus/issues/2170)) ([585d9e9](https://github.com/rshade/finfocus/commit/585d9e9d7382b6db43cc637b0b28043252297c20))


### Dependencies

* update go dependencies ([#2178](https://github.com/rshade/finfocus/issues/2178)) ([25cbdcf](https://github.com/rshade/finfocus/commit/25cbdcfe3f11bc65677071832f710484d3620dc4))


### Documentation

* **budgets:** point config reference links at the cost--budgets anchor ([#2207](https://github.com/rshade/finfocus/issues/2207)) ([88030db](https://github.com/rshade/finfocus/commit/88030dbdd620c0df7786bc744fd69ceb739f19ac))
* **cli:** apply review fixes to the generated CLI reference ([#2216](https://github.com/rshade/finfocus/issues/2216)) ([09e8153](https://github.com/rshade/finfocus/commit/09e81539263c5d4a478bef3d1905fc6c4df3fbfd)), closes [#2196](https://github.com/rshade/finfocus/issues/2196)
* **cli:** point plugin config examples at real plugins ([#2209](https://github.com/rshade/finfocus/issues/2209)) ([56fb36d](https://github.com/rshade/finfocus/commit/56fb36dfaea013cc6f9b0510af3afa651bd82b20)), closes [#2201](https://github.com/rshade/finfocus/issues/2201)
* drop the credential claims for the public pricing plugins ([#2193](https://github.com/rshade/finfocus/issues/2193)) ([47fe53a](https://github.com/rshade/finfocus/commit/47fe53a082b7a497b85c150e7bebc43c53e2db97))
* fix eight broken external links ([#2187](https://github.com/rshade/finfocus/issues/2187)) ([91aacb0](https://github.com/rshade/finfocus/commit/91aacb0c6d75da3674744685fefc7abb80f5dbb4))
* list FinFocus on Context7 with a context7.json ([#2208](https://github.com/rshade/finfocus/issues/2208)) ([e7d303d](https://github.com/rshade/finfocus/commit/e7d303daadedf00cd932497014524970fac86256))
* **plugins:** bring the aws-public page up to date with v0.2.5 ([#2169](https://github.com/rshade/finfocus/issues/2169)) ([c229bc1](https://github.com/rshade/finfocus/commit/c229bc12a70ec5546e956e77abce86e300d1925d))
* remove the competitive comparison guide ([#2186](https://github.com/rshade/finfocus/issues/2186)) ([a1f3cf1](https://github.com/rshade/finfocus/commit/a1f3cf1e665927d6abbc46853584735ee9eb50c9))
* **roadmap:** sync after v0.5.8, promote [#2166](https://github.com/rshade/finfocus/issues/2166), add brainstorm ideas ([#2176](https://github.com/rshade/finfocus/issues/2176)) ([79b1138](https://github.com/rshade/finfocus/commit/79b11388638d7078e8e136c96bff23372811b63e))
* show the real plugin name in the analyzer sample output ([3872558](https://github.com/rshade/finfocus/commit/3872558256093c5a2d3a26538152d28a898b9e5a))

## [0.5.8](https://github.com/rshade/finfocus/compare/v0.5.7...v0.5.8) (2026-11-16)


### Added

* **webui:** mark loading stack tabs without a warning glyph ([#2159](https://github.com/rshade/finfocus/issues/2159)) ([3f4c8fc](https://github.com/rshade/finfocus/commit/3f4c8fc5c5d7b1e11893873b0a3a79a88e8d4636))


### Fixed

* **cli:** bound cost cluster plugin calls with per-call deadlines ([#2147](https://github.com/rshade/finfocus/issues/2147)) ([e1ac4ee](https://github.com/rshade/finfocus/commit/e1ac4ee3f51ad1f0a24e5b670c867666b6b22a04))
* **cli:** exit 2 for cost cluster input the user can fix ([#2129](https://github.com/rshade/finfocus/issues/2129)) ([af2dc3d](https://github.com/rshade/finfocus/commit/af2dc3d0d055dbd199ae3c9937a907fd076afb20))
* **cli:** explain why a cluster report is incomplete ([#2131](https://github.com/rshade/finfocus/issues/2131)) ([d4e233b](https://github.com/rshade/finfocus/commit/d4e233bef581b423115c76a686147f42a6073de0))
* **cli:** ignore a leading v when plugin validate compares versions ([#2145](https://github.com/rshade/finfocus/issues/2145)) ([c9c78f2](https://github.com/rshade/finfocus/commit/c9c78f2613bdea17ab52c82bc4d4cedb8a2d7b65))
* **cli:** name the allocation policy file when it does not parse ([#2134](https://github.com/rshade/finfocus/issues/2134)) ([5b76376](https://github.com/rshade/finfocus/commit/5b7637648fe2eef605dc3f330902a1ca54afaa35))
* **cli:** name the opencost plugin in help examples ([#2136](https://github.com/rshade/finfocus/issues/2136)) ([7cd549a](https://github.com/rshade/finfocus/commit/7cd549a5d7d5128731a3b8096d463b44ace50629))
* **cli:** pick the usage source that serves the requested mode ([#2114](https://github.com/rshade/finfocus/issues/2114)) ([5e51b53](https://github.com/rshade/finfocus/commit/5e51b533aad0a8a1969a7032a5df3b141e1e095d))
* **cli:** record the last-known snapshot when recommendations are dismissed ([#2108](https://github.com/rshade/finfocus/issues/2108)) ([c66e88c](https://github.com/rshade/finfocus/commit/c66e88ca17a8d648d224d51ef6bc491e19436bb2))
* **engine:** ask plugins only for features they advertise ([#2146](https://github.com/rshade/finfocus/issues/2146)) ([67e8f77](https://github.com/rshade/finfocus/commit/67e8f77a2ed91f3ef9ec09129f1789daa9101071))
* **engine:** count a transport deadline as the plugin call timing out ([#2154](https://github.com/rshade/finfocus/issues/2154)) ([4ea40ca](https://github.com/rshade/finfocus/commit/4ea40ca3683dcc73fea90964b08ea699015e7fdb))
* **engine:** keep spec-only plugins reachable and bound Supports probes ([#2155](https://github.com/rshade/finfocus/issues/2155)) ([6545413](https://github.com/rshade/finfocus/commit/65454136e30981f7e0a2cdb5a7365570bfd14f57))
* **engine:** keep the time of day in actual-cost cache keys ([#2110](https://github.com/rshade/finfocus/issues/2110)) ([6684455](https://github.com/rshade/finfocus/commit/6684455dfda07df3e30dfab1676abbdaf63f50d8))
* **engine:** label actual-cost periods by their real length ([#2123](https://github.com/rshade/finfocus/issues/2123)) ([ed7e0e5](https://github.com/rshade/finfocus/commit/ed7e0e58e6710620415c594dbccc261ab0a48ac5))
* **engine:** print cluster window lengths in readable units ([#2133](https://github.com/rshade/finfocus/issues/2133)) ([8ad8495](https://github.com/rshade/finfocus/commit/8ad8495cb38a0a10859cbba86ff8f67089faa448))
* **engine:** scope cluster idle to the selected pods ([#2126](https://github.com/rshade/finfocus/issues/2126)) ([fccc7c9](https://github.com/rshade/finfocus/commit/fccc7c91468ff3567c068b174c9b0f82294c85a0))
* **pluginhost:** report a plugin that exits before it binds ([742f4c3](https://github.com/rshade/finfocus/commit/742f4c33736efddc94631793ca54e55ae83148de))
* **pluginhost:** report a plugin that exits before it binds ([#2112](https://github.com/rshade/finfocus/issues/2112)) ([742f4c3](https://github.com/rshade/finfocus/commit/742f4c33736efddc94631793ca54e55ae83148de))
* **pluginhost:** retry a launch only for a real port collision ([#2127](https://github.com/rshade/finfocus/issues/2127)) ([e212403](https://github.com/rshade/finfocus/commit/e212403eff9a88d42aa5652507cc864646f0bfb7))
* **pluginhost:** stop launch retries once the caller's context ends ([#2125](https://github.com/rshade/finfocus/issues/2125)) ([3fdd987](https://github.com/rshade/finfocus/commit/3fdd98706d4f29c4fb06296169fb555fc3b4a863))
* **prometheus:** warn when node pricing labels come from the live node ([#2124](https://github.com/rshade/finfocus/issues/2124)) ([df1b149](https://github.com/rshade/finfocus/commit/df1b1499bb51dae5eff8fb4fe8b5b68f048d3113))
* **webui:** keep Pulumi preview stderr out of web logs below debug ([#2164](https://github.com/rshade/finfocus/issues/2164)) ([3c245b6](https://github.com/rshade/finfocus/commit/3c245b635649b40527bf7fa0d02f3d889cdf3307))
* **webui:** leave the lone stack tab unmarked until the stream reports ([#2160](https://github.com/rshade/finfocus/issues/2160)) ([923de47](https://github.com/rshade/finfocus/commit/923de47ea98801849fcaaf1e3b4b6933df39957b))


### Dependencies

* bump Go to 1.27.4 for GO-2026-6859 ([#2121](https://github.com/rshade/finfocus/issues/2121)) ([9ae0db0](https://github.com/rshade/finfocus/commit/9ae0db0d9abf3436547f3b7a698b02d97cf7cadd))
* update go dependencies ([#2106](https://github.com/rshade/finfocus/issues/2106)) ([1776066](https://github.com/rshade/finfocus/commit/177606692bedbc81296b7cd4e8b7760a263c6081))
* update go dependencies ([#2117](https://github.com/rshade/finfocus/issues/2117)) ([1d711e4](https://github.com/rshade/finfocus/commit/1d711e45611b0bd7fe2acc38128947cdb9e1b04c))


### Documentation

* **cluster:** explain how the charge rule applies to historical windows ([1c05ba6](https://github.com/rshade/finfocus/commit/1c05ba62ab4b7e0fb4919586b2bbe6879f6f83ee))
* **cluster:** explain how the charge rule applies to historical windows ([#2109](https://github.com/rshade/finfocus/issues/2109)) ([1c05ba6](https://github.com/rshade/finfocus/commit/1c05ba62ab4b7e0fb4919586b2bbe6879f6f83ee))
* **cluster:** explain which plugin prices a workload when several can ([#2120](https://github.com/rshade/finfocus/issues/2120)) ([e43a9ba](https://github.com/rshade/finfocus/commit/e43a9ba61d9c4316845cfe24af74a9743f8ac3d3))
* **cluster:** note that pulumi-stack grouping needs run-rate mode ([2a56fa1](https://github.com/rshade/finfocus/commit/2a56fa17194b0a0810a79f795f9adfcb770cff7b))
* **cluster:** note that pulumi-stack grouping needs run-rate mode ([#2113](https://github.com/rshade/finfocus/issues/2113)) ([2a56fa1](https://github.com/rshade/finfocus/commit/2a56fa17194b0a0810a79f795f9adfcb770cff7b))
* **cluster:** say when system_workloads share charges a pod with no request ([#2144](https://github.com/rshade/finfocus/issues/2144)) ([46b59ae](https://github.com/rshade/finfocus/commit/46b59ae8e8137c47ad212d0844f1748cbad39098))
* point docs links at finfocus.dev ([#2152](https://github.com/rshade/finfocus/issues/2152)) ([3d3a4cf](https://github.com/rshade/finfocus/commit/3d3a4cfad84c2fa9b1878bd577226f0c91a34be8))
* replace CLI flags and commands that do not exist ([#2135](https://github.com/rshade/finfocus/issues/2135)) ([8e78909](https://github.com/rshade/finfocus/commit/8e7890990ddeaaf6d258ffbea54989441403fa62))
* replace placeholder screenshots with real captures ([#2149](https://github.com/rshade/finfocus/issues/2149)) ([4f35716](https://github.com/rshade/finfocus/commit/4f35716e337b6695593636259c368fc82038ee37))
* replace the nonexistent kubecost plugin with opencost ([#2132](https://github.com/rshade/finfocus/issues/2132)) ([c3a39bd](https://github.com/rshade/finfocus/commit/c3a39bd40aa68654ad896da9140551945c96a835))
* **roadmap:** sync with GitHub after v0.5.7 and promote [#2057](https://github.com/rshade/finfocus/issues/2057) ([#2105](https://github.com/rshade/finfocus/issues/2105)) ([e860322](https://github.com/rshade/finfocus/commit/e860322af91453e5e0f3c21faa68ab85c5af131e))
* **troubleshooting:** drop the PLUGIN_TIMEOUT setting nothing reads ([#2128](https://github.com/rshade/finfocus/issues/2128)) ([90c3ad4](https://github.com/rshade/finfocus/commit/90c3ad46d29d90d7b332f79f20609dbd77d9b44f))

## [0.5.7](https://github.com/rshade/finfocus/compare/v0.5.6...v0.5.7) (2026-11-10)


### Added

* **webui:** name the one stack in a tab on a single-stack dashboard ([#2096](https://github.com/rshade/finfocus/issues/2096)) ([835e5f9](https://github.com/rshade/finfocus/commit/835e5f940ccdac015074d966262314646bcce579))


### Fixed

* **analyzer:** print the installed version with one v ([#2095](https://github.com/rshade/finfocus/issues/2095)) ([d7ce7ff](https://github.com/rshade/finfocus/commit/d7ce7ff39a8b0e4542c2a6cf5b217c50a01393c5))
* **cli:** close the log file when a pre-run fails and fix the last Windows tests ([#2089](https://github.com/rshade/finfocus/issues/2089)) ([046d985](https://github.com/rshade/finfocus/commit/046d985af056543cccb7ca1eb1cd8aa346c73da2))
* **webui:** unlock encrypted stacks and stop flagging preview fallbacks ([#2091](https://github.com/rshade/finfocus/issues/2091)) ([6ec5951](https://github.com/rshade/finfocus/commit/6ec5951da5b22a2068332bcf449908b480dd0b53)), closes [#2087](https://github.com/rshade/finfocus/issues/2087) [#2090](https://github.com/rshade/finfocus/issues/2090)


### Documentation

* **architecture:** explain the core shared by every surface ([#2097](https://github.com/rshade/finfocus/issues/2097)) ([4088144](https://github.com/rshade/finfocus/commit/40881442e6bb060267ccfaf6cccfdba028f113ed))

## [0.5.6](https://github.com/rshade/finfocus/compare/v0.5.5...v0.5.6) (2026-11-10)


### Added

* **engine:** send the requested capability in plugin Supports calls ([ac7ab06](https://github.com/rshade/finfocus/commit/ac7ab061e06dcada5ff0b2980238f97725dd32cc)), closes [#2072](https://github.com/rshade/finfocus/issues/2072)
* **recommendations:** show spot recommendations with their interruption risk ([6b519e8](https://github.com/rshade/finfocus/commit/6b519e8f805c12d4899e231430b79e4ec9d5c25c)), closes [#1839](https://github.com/rshade/finfocus/issues/1839)
* **web:** serve --web behind a same-machine HTTPS proxy ([#2041](https://github.com/rshade/finfocus/issues/2041)) ([5b8a501](https://github.com/rshade/finfocus/commit/5b8a5018e399c99b2ef99f8080647e4e4889b68e)), closes [#2036](https://github.com/rshade/finfocus/issues/2036)
* **web:** serve stacks under /s/&lt;stack&gt;/ with a prefix-safe frontend ([#2048](https://github.com/rshade/finfocus/issues/2048)) ([df5d5f6](https://github.com/rshade/finfocus/commit/df5d5f6417f395f9fc6a14529dcf6cc64cb348fa))
* **web:** tidy the recommendations table and spot badges ([a80f16c](https://github.com/rshade/finfocus/commit/a80f16cc8e67c0660a70bdc1844e038c39343ef8)), closes [#2054](https://github.com/rshade/finfocus/issues/2054)
* **webui:** draw cost history in the detail panels and Cost view ([4924c26](https://github.com/rshade/finfocus/commit/4924c260f21693b97963e855bfaee2635e711bcd)), closes [#1939](https://github.com/rshade/finfocus/issues/1939)
* **webui:** serve several stacks from one dashboard with tabs ([45d3900](https://github.com/rshade/finfocus/commit/45d390005119c7fa47b19a139c81724a472ebe24)), closes [#2039](https://github.com/rshade/finfocus/issues/2039)


### Fixed

* **cli:** show recommendation plugin failures in table, TUI, and NDJSON ([210927b](https://github.com/rshade/finfocus/commit/210927b7dcccaf170f00dde031b202b64d856858)), closes [#2060](https://github.com/rshade/finfocus/issues/2060)
* **engine:** ask for ACTUAL_COSTS when routing actual-cost batches ([c8d0e99](https://github.com/rshade/finfocus/commit/c8d0e99e9dd25a95197e7a8aad3e82eeb7e807cb))
* **engine:** bound recommendation page RPCs and keep errored results out of the cache ([3bd3570](https://github.com/rshade/finfocus/commit/3bd3570612ac3097c34697df990c324789f2d889))
* **engine:** follow recommendation page tokens ([d9a4c92](https://github.com/rshade/finfocus/commit/d9a4c92ee9bd03f90b94b976b749861527a8dd39))
* **engine:** give recommendation page RPCs their own two-minute deadline ([022a2b4](https://github.com/rshade/finfocus/commit/022a2b44936468881e5699c9f9273346227abce6))
* **engine:** honor advertised providers on fallback ([#2042](https://github.com/rshade/finfocus/issues/2042)) ([fd51d97](https://github.com/rshade/finfocus/commit/fd51d9741002b670186a70a6421abb52c9085350))
* **engine:** keep completed recommendation batches on failure ([84c904a](https://github.com/rshade/finfocus/commit/84c904aa89c903fc91be56bfd5e87fb0e71013be))
* **engine:** omit the provider region from NDJSON and old properties ([25971b4](https://github.com/rshade/finfocus/commit/25971b4c0506d038aae4de9b10d9560da3432da9))
* **logs:** bound tail time on large log files ([#2050](https://github.com/rshade/finfocus/issues/2050)) ([25fbeba](https://github.com/rshade/finfocus/commit/25fbebab38ab4cda3e62e85acb09e215bec5afc3))
* **pluginupgrade:** add finfocus-spec v0.7.11 hop and upgrade guide ([#2033](https://github.com/rshade/finfocus/issues/2033)) ([6309762](https://github.com/rshade/finfocus/commit/63097628a45fdcd9bc6f81bf242fdf41f6fd17f7))
* **proto:** take the AWS region from the resource's provider ([73e17a4](https://github.com/rshade/finfocus/commit/73e17a41ec174c7596925d186330fb1b77882c58))
* **stackload:** fall back to the step provider when new state names none ([db94fc8](https://github.com/rshade/finfocus/commit/db94fc81b4ab5077aae1b6f5372f6cfcd8b5468f))
* **stackload:** price each side with its own provider region ([30c64bc](https://github.com/rshade/finfocus/commit/30c64bcbae93ea4b5e620ccd5106e80eb28bb811))
* **tui:** keep the spot label inside the recommendations list width ([6eb8700](https://github.com/rshade/finfocus/commit/6eb8700604f9c12fc6de1b6c1f4ff2cf827bb33c))
* **tui:** show action labels in the recommendations view ([ac538ec](https://github.com/rshade/finfocus/commit/ac538eca6eec56520af9da788146d0da8a6b083a))
* **tui:** show the action label in the cost detail recommendations ([c765794](https://github.com/rshade/finfocus/commit/c765794c0791d17d8659cc382539560943b543d5))
* **web:** keep focus where the user moved it during a slow route mount ([#2035](https://github.com/rshade/finfocus/issues/2035)) ([ffc187a](https://github.com/rshade/finfocus/commit/ffc187a6a08f24668479c00c1f172126fe690d48))
* **web:** stop logs status probe from 404 ([#2040](https://github.com/rshade/finfocus/issues/2040)) ([52794a4](https://github.com/rshade/finfocus/commit/52794a4ab0bd4817f830eacf685b95537eee7c07))
* **web:** tighten logs view accessibility ([#2045](https://github.com/rshade/finfocus/issues/2045)) ([2a8fcdf](https://github.com/rshade/finfocus/commit/2a8fcdf86112ff880e37a7e939f224c135a96aa4)), closes [#2015](https://github.com/rshade/finfocus/issues/2015)
* **webui:** keep focus on the stack tab after a switch ([bf1b05d](https://github.com/rshade/finfocus/commit/bf1b05d0f29f599f0e2ae8311aa6ade9b66692cd))
* **webui:** start a stack from its own page and point locked tabs to Overview ([b033f9f](https://github.com/rshade/finfocus/commit/b033f9f9208744416b93696dcb968b3f211461fe))


### Dependencies

* bump finfocus-spec to v0.7.12 ([7aad7d6](https://github.com/rshade/finfocus/commit/7aad7d64600ee1ff7ce8dbfa9027f03a9a3f84eb))
* update go dependencies ([#2027](https://github.com/rshade/finfocus/issues/2027)) ([54ec590](https://github.com/rshade/finfocus/commit/54ec590dd9345caadea086616e6ea4996c6d6d7f))
* update go dependencies ([#2034](https://github.com/rshade/finfocus/issues/2034)) ([a2690ce](https://github.com/rshade/finfocus/commit/a2690ce34b819cf9b04fc4f12e5b302af559def1))
* update go dependencies ([#2058](https://github.com/rshade/finfocus/issues/2058)) ([35caf88](https://github.com/rshade/finfocus/commit/35caf88f3a00d63e83983bf8eaea28ce0e1bb466))
* update go dependencies ([#2084](https://github.com/rshade/finfocus/issues/2084)) ([cf80d44](https://github.com/rshade/finfocus/commit/cf80d44ee080500307cddbef24beb98df2641030))
* update module github.com/pulumi/pulumi/sdk/v3 to v3.274.0 ([#2032](https://github.com/rshade/finfocus/issues/2032)) ([a8ee448](https://github.com/rshade/finfocus/commit/a8ee448932fd3da4412f9fecbe2352583fcfa28a))


### Changed

* **web:** make stores, ESC and passphrase per-stack-safe ([#2055](https://github.com/rshade/finfocus/issues/2055)) ([11beb60](https://github.com/rshade/finfocus/commit/11beb6056f27ab714eb297e9533f76f2ada5912e))


### Documentation

* **spec:** record web-ui follow-up [#2054](https://github.com/rshade/finfocus/issues/2054) for spot recommendations ([7aff919](https://github.com/rshade/finfocus/commit/7aff9197b99571fab39a31f2e41bc04830f84bf7))
* **spec:** renumber spot recommendations spec to 2014 ([67426bc](https://github.com/rshade/finfocus/commit/67426bcd9c4122b0f031c8ba549fc157bce7a37f)), closes [#1839](https://github.com/rshade/finfocus/issues/1839)

## [0.5.5](https://github.com/rshade/finfocus/compare/v0.5.4...v0.5.5) (2026-11-04)


### Added

* **analyzer:** show the spot label in diagnostics and fix two spot display gaps ([#2012](https://github.com/rshade/finfocus/issues/2012)) ([7ca074e](https://github.com/rshade/finfocus/commit/7ca074e4fe3914a04ee8a5349959453518f12022))
* **cli:** add robust-median method to cost anomalies ([#2022](https://github.com/rshade/finfocus/issues/2022)) ([515ba26](https://github.com/rshade/finfocus/commit/515ba263905982849ba653cb91f450abd87a9340))
* **cluster:** split cluster spend by capacity type ([#2006](https://github.com/rshade/finfocus/issues/2006)) ([bfb827d](https://github.com/rshade/finfocus/commit/bfb827d341991ede04611fb2b9e7fc6f5e9429f5))
* **engine:** report spot share and weighted interruption risk in totals ([#1837](https://github.com/rshade/finfocus/issues/1837)) ([#2008](https://github.com/rshade/finfocus/issues/2008)) ([1fec31a](https://github.com/rshade/finfocus/commit/1fec31a922fcc7628f3ffc489e10587bf68d8928))
* **engine:** show spot pricing and interruption risk on every cost surface ([#2007](https://github.com/rshade/finfocus/issues/2007)) ([aca65c0](https://github.com/rshade/finfocus/commit/aca65c0869982ee4e5f3e8ee03765a77e190e248))
* **engine:** show spot savings vs on-demand from the plugin's equivalent ([#1838](https://github.com/rshade/finfocus/issues/1838)) ([#2009](https://github.com/rshade/finfocus/issues/2009)) ([30c2de3](https://github.com/rshade/finfocus/commit/30c2de3e0f59424f37d13224af46eabc3bbc83cc))
* **history:** store a daily actual-cost series per stack ([#1996](https://github.com/rshade/finfocus/issues/1996)) ([8bdc91e](https://github.com/rshade/finfocus/commit/8bdc91eb5451c7e13e8d8667f0078169c5d6852d))
* **web:** add opt-in Logs view and finfocus logs command ([#2017](https://github.com/rshade/finfocus/issues/2017)) ([b7452de](https://github.com/rshade/finfocus/commit/b7452de824f6600f5a918bf49960471bef4f533c))


### Fixed

* **anomalies:** read the daily series from the loaded stack and harden the web path ([#2023](https://github.com/rshade/finfocus/issues/2023)) ([6569a56](https://github.com/rshade/finfocus/commit/6569a56bf4e444a60b58570054795dc6b8329e77))
* **cli:** count a Pulumi replacement once in the estimate and recommendations inventory ([#1995](https://github.com/rshade/finfocus/issues/1995)) ([0a38614](https://github.com/rshade/finfocus/commit/0a38614241f9413bd9ed7e1de08cc2cc41f33750))
* **cli:** warn when a project config shadows a value config set just wrote ([#1994](https://github.com/rshade/finfocus/issues/1994)) ([d2f8168](https://github.com/rshade/finfocus/commit/d2f8168d0436610fe36021fecc4273d869e6376f))
* **forecast:** forecast the whole live stack, not only the preview's changes ([#2001](https://github.com/rshade/finfocus/issues/2001)) ([d9092df](https://github.com/rshade/finfocus/commit/d9092df523157a4195855b35a70a163f4306be45))
* **terraform:** resolve symlinks before comparing a directory with the git root ([#1992](https://github.com/rshade/finfocus/issues/1992)) ([8eec3bd](https://github.com/rshade/finfocus/commit/8eec3bd3753d8182bdf30ac784817a6c94e43e95))
* **webui:** drop the doubled period after Use scorer and match the budget percentages ([#1993](https://github.com/rshade/finfocus/issues/1993)) ([42393c8](https://github.com/rshade/finfocus/commit/42393c8b67228ef8149384de67cc2cffe1c31670))
* **webui:** say why the forecast is empty when unchanged resources were left out ([#1999](https://github.com/rshade/finfocus/issues/1999)) ([c34251b](https://github.com/rshade/finfocus/commit/c34251bc5455bae9a806509244b09eccc3a8bb41))


### Dependencies

* update go dependencies ([#2004](https://github.com/rshade/finfocus/issues/2004)) ([79c01be](https://github.com/rshade/finfocus/commit/79c01be475df75faeb9dce6b29001eed80284e01))


### Documentation

* **readme:** add a Support section that says where to open issues ([#1976](https://github.com/rshade/finfocus/issues/1976)) ([9f44eee](https://github.com/rshade/finfocus/commit/9f44eee564aa5133850cdb6b846da1b741bce5bc))

## [0.5.4](https://github.com/rshade/finfocus/compare/v0.5.3...v0.5.4) (2026-10-31)


### Added

* **carbon:** report provider-published historical carbon emissions ([#1922](https://github.com/rshade/finfocus/issues/1922)) ([f3d09f5](https://github.com/rshade/finfocus/commit/f3d09f5e50f5f4e6fc724201eb2502b3321f593d)), closes [#1920](https://github.com/rshade/finfocus/issues/1920)
* **cli:** add cost anomalies command and Anomalies dashboard page ([#1965](https://github.com/rshade/finfocus/issues/1965)) ([5ff467d](https://github.com/rshade/finfocus/commit/5ff467d9a37f6b20c5e979bdf4068c51052a8f00))
* **forecast:** ARIMA spend forecast with drivers, web hook, and Forecast view ([#1931](https://github.com/rshade/finfocus/issues/1931)) ([3111da2](https://github.com/rshade/finfocus/commit/3111da24c0a85d7924895973e3611d61befdb468))
* **history:** import Pulumi Cloud update history into cost actual ([#1913](https://github.com/rshade/finfocus/issues/1913)) ([670daba](https://github.com/rshade/finfocus/commit/670daba92204f82a5669914e337c4bf49f70b62c))
* **overview:** give pulumi preview its own loading phase ([#1935](https://github.com/rshade/finfocus/issues/1935)) ([5d39d05](https://github.com/rshade/finfocus/commit/5d39d055b48f5f73f760bdcd954bc001106deb14))
* **overview:** show dependency blast radius in detail views ([#1926](https://github.com/rshade/finfocus/issues/1926)) ([bd38e54](https://github.com/rshade/finfocus/commit/bd38e5497780c3a7c00b586c101bee232e9272ce))
* **web-ui:** add historical carbon report view ([#1925](https://github.com/rshade/finfocus/issues/1925)) ([d77ae24](https://github.com/rshade/finfocus/commit/d77ae246b57d81a42788c40334c456a76920da48))
* **webui:** explain Pulumi Cloud history modes on the Config page ([#1914](https://github.com/rshade/finfocus/issues/1914)) ([277b6ff](https://github.com/rshade/finfocus/commit/277b6ffb077b2f5924a18c369f2be82e393fccf2))
* **webui:** expose cost history view, diff, and resource series ([#1938](https://github.com/rshade/finfocus/issues/1938)) ([b2457e0](https://github.com/rshade/finfocus/commit/b2457e0f5fdc69c5c9c2c16fc3d3c46c51278de6))
* **webui:** expose recommendation lifecycle history ([#1933](https://github.com/rshade/finfocus/issues/1933)) ([9896f36](https://github.com/rshade/finfocus/commit/9896f36ba271e23e669846f2e85fa9350116e957))
* **webui:** show recommendation lifecycle in the detail panel ([#1936](https://github.com/rshade/finfocus/issues/1936)) ([ac87b09](https://github.com/rshade/finfocus/commit/ac87b09adc5eadf1b79c380822303d98cbc8154a)), closes [#1934](https://github.com/rshade/finfocus/issues/1934)


### Fixed

* **analyzer:** serve policy packs through a pulumi-language-finfocus host ([#1917](https://github.com/rshade/finfocus/issues/1917)) ([a89a46b](https://github.com/rshade/finfocus/commit/a89a46b1b9215955dca6694602e85db74e78bb66))
* **cli:** describe --cache-ttl 0 as disabling the cache ([#1930](https://github.com/rshade/finfocus/issues/1930)) ([4c538dc](https://github.com/rshade/finfocus/commit/4c538dc2affaded9dca88de6a37c50173ff8b336)), closes [#1929](https://github.com/rshade/finfocus/issues/1929)
* **cli:** emit valid JSON and NDJSON for a Terraform plan with no changes ([#1960](https://github.com/rshade/finfocus/issues/1960)) ([5704638](https://github.com/rshade/finfocus/commit/5704638bd884bdb0e806f6af997780a05aad9301))
* **cli:** exit 2 for a bad --output on config validate and conformance ([#1964](https://github.com/rshade/finfocus/issues/1964)) ([68fb231](https://github.com/rshade/finfocus/commit/68fb23104982bcdca315978005ef4663fce79027))
* **cli:** exit 2 for an unsupported --output on every command ([#1946](https://github.com/rshade/finfocus/issues/1946)) ([4db6330](https://github.com/rshade/finfocus/commit/4db6330115c634d4e6470756c88f3b1cabad09f5))
* **cli:** exit 2 for invalid cost cluster dates and flags ([#1966](https://github.com/rshade/finfocus/issues/1966)) ([8c78fa9](https://github.com/rshade/finfocus/commit/8c78fa99234c30ae910c85e2e94e66cd7fe62825))
* **config:** name the key when config set cannot write it ([#1947](https://github.com/rshade/finfocus/issues/1947)) ([601c385](https://github.com/rshade/finfocus/commit/601c385c5f118ddfc2815c762e30f144a6d43cdf))
* **engine:** align clamped daily costs and skip later resources ([4d8b69f](https://github.com/rshade/finfocus/commit/4d8b69fe11980913acaee57bc3f3c72000a2ae41))
* **engine:** start actual cost at the resource's creation time ([d5aa446](https://github.com/rshade/finfocus/commit/d5aa44604671dfd32c723a3a1d54fa4542777909))
* **webui:** keep focus the user moved when a detail dialog closes ([#1932](https://github.com/rshade/finfocus/issues/1932)) ([907b720](https://github.com/rshade/finfocus/commit/907b72023df86c498efbcb84fdf4495432c72a8a))
* **webui:** log why a web preview failed ([30d6c53](https://github.com/rshade/finfocus/commit/30d6c5306c61ef9250a8586e476dcc92e42734f5))
* **webui:** wrap long tokens in the error banner ([#1928](https://github.com/rshade/finfocus/issues/1928)) ([40ca8c5](https://github.com/rshade/finfocus/commit/40ca8c56aa41d4524edec1dd04d63b52cc404bf3))


### Documentation

* drop private test project from CLAUDE.md ([#1940](https://github.com/rshade/finfocus/issues/1940)) ([91a156f](https://github.com/rshade/finfocus/commit/91a156f9baf693d27d14273c2d84f8d973c4c89c))
* **roadmap:** sync ROADMAP.md with GitHub issues ([ff81ca0](https://github.com/rshade/finfocus/commit/ff81ca04cb2e4a455a8901b3c1be494f78e908cd))
* trim CLAUDE.md recent changes and sync the roadmap ([#1942](https://github.com/rshade/finfocus/issues/1942)) ([08fdb53](https://github.com/rshade/finfocus/commit/08fdb534cd8c09ae8158a5ffed942e5f9f5bf7e0))

## [0.5.3](https://github.com/rshade/finfocus/compare/v0.5.2...v0.5.3) (2026-10-27)


### Added

* **cli:** load Pulumi state and preview through one shared stack loader ([#1909](https://github.com/rshade/finfocus/issues/1909)) ([f851fe4](https://github.com/rshade/finfocus/commit/f851fe4e092da0f80959459a0f3fa9d75878a281))
* **registry:** add aws-ce plugin ([#1906](https://github.com/rshade/finfocus/issues/1906)) ([816a8f8](https://github.com/rshade/finfocus/commit/816a8f8ca4123cc1388ede1bbbd99173d61206b8))


### Fixed

* **cli:** surface incomplete stack data and deduplicate web replacements ([#1911](https://github.com/rshade/finfocus/issues/1911)) ([a37be77](https://github.com/rshade/finfocus/commit/a37be7735cb8086c378f109732dabe40679a04e8))
* **webui:** recalculate an estimate when an edited value loses focus ([#1907](https://github.com/rshade/finfocus/issues/1907)) ([507d44a](https://github.com/rshade/finfocus/commit/507d44a786ce34520b1a479e3d87301d5dbde663))


### Documentation

* **specs:** add analyzer language plugin spec for Pulumi 3.270+ ([#1900](https://github.com/rshade/finfocus/issues/1900)) ([0efe9bb](https://github.com/rshade/finfocus/commit/0efe9bb4d1c9a465ab9a5d036a7f021b4bce6aca)), closes [#1895](https://github.com/rshade/finfocus/issues/1895)
* tell the two installation pages apart ([#1898](https://github.com/rshade/finfocus/issues/1898)) ([da406d0](https://github.com/rshade/finfocus/commit/da406d0113ddb8ec1250909bd29add1429d6e3ec))

## [0.5.2](https://github.com/rshade/finfocus/compare/v0.5.1...v0.5.2) (2026-10-22)


### Added

* **cli:** price OpenTofu and Terraform projects from a plan ([#1891](https://github.com/rshade/finfocus/issues/1891)) ([0cab5b0](https://github.com/rshade/finfocus/commit/0cab5b0f1497a97a1ee2e65ceaa05e1c35feded6))
* **webui:** polish Terraform and OpenTofu overview presentation ([#1892](https://github.com/rshade/finfocus/issues/1892)) ([2afe89f](https://github.com/rshade/finfocus/commit/2afe89f31833a5b4f34f812f5ac950ad9b7195ab))


### Fixed

* **analyzer:** report achievable savings in the stack summary ([#1885](https://github.com/rshade/finfocus/issues/1885)) ([34eae8f](https://github.com/rshade/finfocus/commit/34eae8f77fe41693a1534d58db6eb1efad8ba4a7))
* **cli:** flag an empty plan in cost projected instead of a silent $0 ([#1897](https://github.com/rshade/finfocus/issues/1897)) ([c39f70b](https://github.com/rshade/finfocus/commit/c39f70be07e1f65508aecb30ec9eb68f2f71111f)), closes [#1878](https://github.com/rshade/finfocus/issues/1878)
* **engine:** total achievable savings instead of summing alternatives ([#1894](https://github.com/rshade/finfocus/issues/1894)) ([cedaa23](https://github.com/rshade/finfocus/commit/cedaa23eac6718bc9aeed7811759f76a4b4eba35)), closes [#1890](https://github.com/rshade/finfocus/issues/1890)
* **registry:** match repository-prefixed assets on plugin install by URL ([#1893](https://github.com/rshade/finfocus/issues/1893)) ([77676fc](https://github.com/rshade/finfocus/commit/77676fc4bb4ffc47f37703dd0cc0f03b3d931fbb)), closes [#1877](https://github.com/rshade/finfocus/issues/1877)


### Documentation

* fix homepage title, descriptions, social image and sitemap ([#1889](https://github.com/rshade/finfocus/issues/1889)) ([6141520](https://github.com/rshade/finfocus/commit/61415203e1b5e1ef07e8c677b102bf0a1f81e015))
* link each plugin and vendor page to its official product ([#1886](https://github.com/rshade/finfocus/issues/1886)) ([47d70ae](https://github.com/rshade/finfocus/commit/47d70aeee694561708447b38db659f46cc47d21d))
* **readme:** lead with the pull request comment and a 4-line workflow ([#1896](https://github.com/rshade/finfocus/issues/1896)) ([5ac7ed9](https://github.com/rshade/finfocus/commit/5ac7ed957829c544ce74f727416eb2c85cc84e6d))

## [0.5.1](https://github.com/rshade/finfocus/compare/v0.5.0...v0.5.1) (2026-10-21)


### Added

* **overview:** hint at the web dashboard and open it with w ([#1875](https://github.com/rshade/finfocus/issues/1875)) ([3b3ff71](https://github.com/rshade/finfocus/commit/3b3ff7111a04fae8ee0af04735a50a79659ecc6f))
* **pluginhost:** deliver Pulumi ESC variables to plugins ([#1868](https://github.com/rshade/finfocus/issues/1868)) ([a95cd5b](https://github.com/rshade/finfocus/commit/a95cd5b6476462adb9f58225d4ed748d0707192a))
* **recommendations:** merge plugin lifecycle history ([#1854](https://github.com/rshade/finfocus/issues/1854)) ([3cb7ded](https://github.com/rshade/finfocus/commit/3cb7ded11d064fe10d75d6c4d601fc4c14bb71c2))
* **registry:** deprecate the legacy jev catalog entry ([#1856](https://github.com/rshade/finfocus/issues/1856)) ([c40b1e0](https://github.com/rshade/finfocus/commit/c40b1e0493fc973958f0c70ff067cdb9b93c5187))
* **skills:** add cost-check and cost-drift agent skills ([#1866](https://github.com/rshade/finfocus/issues/1866)) ([03c49eb](https://github.com/rshade/finfocus/commit/03c49ebc3d03d0fe994a85a5557c199b0d72d335))


### Fixed

* **e2e:** pin kind e2e to finfocus-plugin-aws-public v0.2.4 ([#1884](https://github.com/rshade/finfocus/issues/1884)) ([e1f9930](https://github.com/rshade/finfocus/commit/e1f9930761f39a5e94195018bc657518cb1640de))
* **engine:** retry rate-limited plugin calls ([#1874](https://github.com/rshade/finfocus/issues/1874)) ([a4b22ac](https://github.com/rshade/finfocus/commit/a4b22ac84e894567afbe2a167b8021313a9c169e))
* **pluginupgrade:** add hops for finfocus-spec v0.7.8 and v0.7.9 ([#1880](https://github.com/rshade/finfocus/issues/1880)) ([e369027](https://github.com/rshade/finfocus/commit/e369027090d10d581392bd163cf79a5c3ab5c1ed))
* **skills:** stop on an empty plan and drop the derived overall drift ([#1876](https://github.com/rshade/finfocus/issues/1876)) ([3000892](https://github.com/rshade/finfocus/commit/300089204c186b8eba2c67d27444b28a4beb09c2))
* **web:** show Pulumi ESC in the plugin setting status ([#1882](https://github.com/rshade/finfocus/issues/1882)) ([081acfb](https://github.com/rshade/finfocus/commit/081acfb03e29610c862ea808c524834cc2d8ef2f))


### Documentation

* **constitution:** require web parity for user-facing CLI features ([#1864](https://github.com/rshade/finfocus/issues/1864)) ([220dbe7](https://github.com/rshade/finfocus/commit/220dbe7df59eccf690fe4351ce34839e7b2ad28e))
* refresh finfocus-spec version and loosen the prometheus module test ([#1881](https://github.com/rshade/finfocus/issues/1881)) ([39d6754](https://github.com/rshade/finfocus/commit/39d6754e9182dfdb640acc74ac23019d9c78d773))
* **roadmap:** sync with GitHub after v0.5.0 ([#1852](https://github.com/rshade/finfocus/issues/1852)) ([2a76671](https://github.com/rshade/finfocus/commit/2a76671333ad311e15992e3ecc0d578860184f0a))

## [0.5.0](https://github.com/rshade/finfocus/compare/v0.4.6...v0.5.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **plugins/scorer:** The jev plugin module, binary, build targets and scoring plugin name are now scorer. Replace TYPESAFE_API_KEY with SCORER_API_KEY and JEV_* configuration with the documented SCORER_* equivalents; select SCORER_BACKEND=jev or clef and set SCORER_CLEF_ACCOUNT_ID for hosted Clef. Legacy environment variables are no longer read. Existing jev installations remain separate and require an explicit scorer install and configuration migration.

### Added

* **carbon:** add offline EC2 carbon estimates ([#1842](https://github.com/rshade/finfocus/issues/1842)) ([7767e6b](https://github.com/rshade/finfocus/commit/7767e6b1f01b42bf32678f1fffd7e23d91fb95aa))
* **cli:** list latest plugin by default ([#1834](https://github.com/rshade/finfocus/issues/1834)) ([78ebf00](https://github.com/rshade/finfocus/commit/78ebf005c86dd2524ec05dd085b36950cd7a7c57))
* **cli:** pass usage profile to plugins ([#1823](https://github.com/rshade/finfocus/issues/1823)) ([606bf2a](https://github.com/rshade/finfocus/commit/606bf2a6a9156db279bcec5e00b5db25d1912dae))
* **estimate:** hide known non-billable picker resources ([#1825](https://github.com/rshade/finfocus/issues/1825)) ([1597365](https://github.com/rshade/finfocus/commit/1597365be9aec512d99a6e924f913cd741e36a98))
* **skills:** add plugin-manage agent skill ([#1833](https://github.com/rshade/finfocus/issues/1833)) ([9a5dfa3](https://github.com/rshade/finfocus/commit/9a5dfa37cf0e3c3d791c55895ce0a4927b5f15d0))
* **tui:** lazy-load detail cost history ([#1845](https://github.com/rshade/finfocus/issues/1845)) ([985f715](https://github.com/rshade/finfocus/commit/985f71555b532eac3123353cd03d225969de17c4))
* **webui:** add a plugin catalog and settings page ([#1796](https://github.com/rshade/finfocus/issues/1796)) ([f53294c](https://github.com/rshade/finfocus/commit/f53294c4c03d37ad7f7f8c1ad68f38ac4529a8ec))
* **webui:** view and edit config in the dashboard ([#1789](https://github.com/rshade/finfocus/issues/1789)) ([b03a23d](https://github.com/rshade/finfocus/commit/b03a23db8d6d43688811f7d120b66bd33f04507f))


### Fixed

* **cli:** config get budget keys, plugin list order, estimate --modify, history dir gate ([#1811](https://github.com/rshade/finfocus/issues/1811)) ([4008d7a](https://github.com/rshade/finfocus/commit/4008d7a468b8fd71e3979ad1e9d52d09a08111c0))
* **cli:** resolve config get against the project tier ([#1822](https://github.com/rshade/finfocus/issues/1822)) ([327afbc](https://github.com/rshade/finfocus/commit/327afbca07fd4b223edef2cf633bb87fd5b6873d))
* **cli:** shut down web and overview TUI cleanly on exit ([#1813](https://github.com/rshade/finfocus/issues/1813)) ([a9ce50a](https://github.com/rshade/finfocus/commit/a9ce50a7938d6193185bc3650f451f84d15ed737))
* **cli:** stop mcp-server on SIGINT/SIGTERM and test --web grandchild reaping ([#1826](https://github.com/rshade/finfocus/issues/1826)) ([4f5dfe1](https://github.com/rshade/finfocus/commit/4f5dfe146603f8206e3e8435ea505786c7dac1e2))
* **config:** apply project-tier cost.budgets and output.default_format ([#1807](https://github.com/rshade/finfocus/issues/1807)) ([b2db677](https://github.com/rshade/finfocus/commit/b2db677407d7be2d787730297d65683da78060b1))
* **deps:** update go dependencies ([#1778](https://github.com/rshade/finfocus/issues/1778)) ([38d57b0](https://github.com/rshade/finfocus/commit/38d57b0edb5e5925262f4b4ce65cf1a97463dd24))
* **engine:** treat Supports validation errors as decline, price NAT gateways, align overview actual cost ([#1810](https://github.com/rshade/finfocus/issues/1810)) ([32e89ac](https://github.com/rshade/finfocus/commit/32e89aca5a50b349111e87195512b2bcc2ac695a))
* **history:** create the compaction temp file exclusively and gate its name ([#1820](https://github.com/rshade/finfocus/issues/1820)) ([c48c175](https://github.com/rshade/finfocus/commit/c48c175bba1b0a433f6f8268bb506e3571b87468)), closes [#1811](https://github.com/rshade/finfocus/issues/1811)
* **registry:** install plugins where discovery reads them ([#1769](https://github.com/rshade/finfocus/issues/1769)) ([3d26058](https://github.com/rshade/finfocus/commit/3d26058bdb41c410263a1052c648a1b9a446f312))
* repair main CI after dependency bumps ([#1794](https://github.com/rshade/finfocus/issues/1794)) ([0da2a71](https://github.com/rshade/finfocus/commit/0da2a7107cabe9e4c10f7b408ac356bcc26f8b23))
* show costs for preview-only resources, plugin settings and flag-error fixes ([#1804](https://github.com/rshade/finfocus/issues/1804)) ([59f175f](https://github.com/rshade/finfocus/commit/59f175fee5f72212a7c92b803d19e8186a58b62d))
* **webui:** config page review follow-ups ([#1795](https://github.com/rshade/finfocus/issues/1795)) ([0fed824](https://github.com/rshade/finfocus/commit/0fed8246dcf4a7244dfe9b09c289c4666f4ac7fd))
* **webui:** do not restore secret-envelope maps and release query before error write ([#1818](https://github.com/rshade/finfocus/issues/1818)) ([c9634c6](https://github.com/rshade/finfocus/commit/c9634c66344af44f8dfe394cd7c47436b1b1a93a))
* **webui:** feed Run preview into Estimate and Overview and expose state-only status ([#1814](https://github.com/rshade/finfocus/issues/1814)) ([bea7d82](https://github.com/rshade/finfocus/commit/bea7d82a903e28b28634e27c296f753adfd22709))
* **webui:** keep Run preview state, budget and dismissals consistent ([#1817](https://github.com/rshade/finfocus/issues/1817)) ([7eaa85b](https://github.com/rshade/finfocus/commit/7eaa85bd9c04c52b3905245df62823fd145b75b2))
* **webui:** redaction, recommendation details, stream auth, estimate editor ([#1812](https://github.com/rshade/finfocus/issues/1812)) ([96bf531](https://github.com/rshade/finfocus/commit/96bf531b48fd74426034621ff785f14d895d905d))


### Performance

* **cli:** overlap overview plugin open with loading ([#1815](https://github.com/rshade/finfocus/issues/1815)) ([9a9ee3b](https://github.com/rshade/finfocus/commit/9a9ee3b52694f7209b9f08410b1bcae67008c20f))


### Changed

* **plugins/scorer:** add Jev and Clef backends ([#1819](https://github.com/rshade/finfocus/issues/1819)) ([aa6da86](https://github.com/rshade/finfocus/commit/aa6da86963cb223ccc46c2b53b2080ea9cf293ea))
* structural cleanups for config budgets, enrichment, supports, settings and web signals ([#1828](https://github.com/rshade/finfocus/issues/1828)) ([50e66df](https://github.com/rshade/finfocus/commit/50e66df502a93752aa7a20412345f539bb55c9b6))
* **webui:** redact in a single pass instead of drop-then-restore ([#1827](https://github.com/rshade/finfocus/issues/1827)) ([93b7c1b](https://github.com/rshade/finfocus/commit/93b7c1b064e9f649f3af4306855de1a159eb85ab))
* **webui:** return unavailable estimate baseline as 200 with a marker ([#1821](https://github.com/rshade/finfocus/issues/1821)) ([3801ea9](https://github.com/rshade/finfocus/commit/3801ea9a68d20cc778964cff9756cf6e7bee10f7))
* **webui:** typed RunStatus, explicit stream states, retryable preview pricing failure ([#1824](https://github.com/rshade/finfocus/issues/1824)) ([1c6f548](https://github.com/rshade/finfocus/commit/1c6f548eccc3a2514a42234d4295e09f982e5cc2))


### Documentation

* **roadmap:** add web UI settings and plugin setup work ([#1767](https://github.com/rshade/finfocus/issues/1767)) ([89d1ef6](https://github.com/rshade/finfocus/commit/89d1ef621b2305ad07ed3b3a8d25184a12dcb64e))
* **roadmap:** sync with GitHub after 16 closures ([#1835](https://github.com/rshade/finfocus/issues/1835)) ([9556a35](https://github.com/rshade/finfocus/commit/9556a35ca6db4151879b799a8f24c83892dd455a))

## [0.4.6](https://github.com/rshade/finfocus/compare/v0.4.5...v0.4.6) (2026-10-09)


### Added

* **web:** add finfocus --web localhost browser dashboard ([#1736](https://github.com/rshade/finfocus/issues/1736)) ([03628d0](https://github.com/rshade/finfocus/commit/03628d02d0aa918a6d475d42a1d767e4d047eee0))


### Fixed

* **deps:** expand Renovate security update coverage ([#1747](https://github.com/rshade/finfocus/issues/1747)) ([24236a5](https://github.com/rshade/finfocus/commit/24236a53c01c11ba35ab6759859266cad9ece938))
* **deps:** update dompurify to v3.4.16 in docs ([#1760](https://github.com/rshade/finfocus/issues/1760)) ([a8e58e9](https://github.com/rshade/finfocus/commit/a8e58e9f6052d05fc424d145d5b8ce9429bba1f3))
* **deps:** update go dependencies ([#1746](https://github.com/rshade/finfocus/issues/1746)) ([071d0e6](https://github.com/rshade/finfocus/commit/071d0e640f456a971fc2308b5eb1cbf31290015a))
* **deps:** update golang.org/x/net to v0.60.0 and CI Go to 1.27.2 ([#1754](https://github.com/rshade/finfocus/issues/1754)) ([4383b26](https://github.com/rshade/finfocus/commit/4383b26266c0b3f3f532be9ca8f8577abd0ec0bb))
* **webui:** address [#1736](https://github.com/rshade/finfocus/issues/1736) review follow-ups ([#1755](https://github.com/rshade/finfocus/issues/1755)) ([760d808](https://github.com/rshade/finfocus/commit/760d808676530d487a5b124a9044959c22e264ca))


### Documentation

* **github:** correct stale facts in the Copilot code-review skill ([#1729](https://github.com/rshade/finfocus/issues/1729)) ([f5ca6d6](https://github.com/rshade/finfocus/commit/f5ca6d67d5e6ca4ad2ecc2d69d50852abbb681d9))
* **roadmap:** sync with GitHub issues ([#1759](https://github.com/rshade/finfocus/issues/1759)) ([ca0953e](https://github.com/rshade/finfocus/commit/ca0953ef2ea2bd8f25e3ad6cceaaf0925f205f03)), closes [#1736](https://github.com/rshade/finfocus/issues/1736)
* **web:** document the finfocus --web dashboard ([#1756](https://github.com/rshade/finfocus/issues/1756)) ([eb83650](https://github.com/rshade/finfocus/commit/eb8365037ea6ebbae068d9825aaefbc4e8cab996)), closes [#1736](https://github.com/rshade/finfocus/issues/1736)

## [0.4.5](https://github.com/rshade/finfocus/compare/v0.4.4...v0.4.5) (2026-10-06)


### Added

* **cli:** add cost forecast from plugin growth ([#1715](https://github.com/rshade/finfocus/issues/1715)) ([0622f7f](https://github.com/rshade/finfocus/commit/0622f7f9bfb1e5f256564da0512d59f335add132)), closes [#364](https://github.com/rshade/finfocus/issues/364)
* **cluster:** price historical windows from a Prometheus usage source ([#1717](https://github.com/rshade/finfocus/issues/1717)) ([d474f27](https://github.com/rshade/finfocus/commit/d474f27082a1345444943de078e9282f88bb5458))
* **registry:** add flexera plugin ([#1725](https://github.com/rshade/finfocus/issues/1725)) ([c5606a0](https://github.com/rshade/finfocus/commit/c5606a0a0d120cd78b586a2f1e1aa8ea1388b5b9))
* **registry:** add opencost plugin ([#1720](https://github.com/rshade/finfocus/issues/1720)) ([acc0dbf](https://github.com/rshade/finfocus/commit/acc0dbfd00f3c8247120b9710a079a74082fe74f))
* **registry:** add vantage plugin ([#1724](https://github.com/rshade/finfocus/issues/1724)) ([6c92036](https://github.com/rshade/finfocus/commit/6c920362fb9102e83a9442ac1012efdb804aa52b))


### Performance

* **cli:** run stack export and preview concurrently in overview ([#1723](https://github.com/rshade/finfocus/issues/1723)) ([aa97c53](https://github.com/rshade/finfocus/commit/aa97c534d08f52b89be21f63d34b0aaa33d715d1)), closes [#691](https://github.com/rshade/finfocus/issues/691)
* **registry:** open plugins concurrently in Registry.Open ([#1713](https://github.com/rshade/finfocus/issues/1713)) ([bc27ad5](https://github.com/rshade/finfocus/commit/bc27ad50f266b2c419c719cc30c73e50b6af5b6b))


### Documentation

* **claude:** trim CLAUDE.md to commands and gotchas ([#1722](https://github.com/rshade/finfocus/issues/1722)) ([a8bcab4](https://github.com/rshade/finfocus/commit/a8bcab43f37c97e573bdcbab7eeaa34604773e28))
* **plugins:** fold kubecost into opencost and drop the planned page ([#1721](https://github.com/rshade/finfocus/issues/1721)) ([ed19769](https://github.com/rshade/finfocus/commit/ed19769c36b8d08639b88692c10646dfbdedf3c7))

## [0.4.4](https://github.com/rshade/finfocus/compare/v0.4.3...v0.4.4) (2026-10-05)


### Added

* **budget:** send Slack and webhook notifications for budget alerts ([#1708](https://github.com/rshade/finfocus/issues/1708)) ([6824279](https://github.com/rshade/finfocus/commit/68242796c57149d14199dbb26eed8d19b0181bd9))
* **overview:** expand Kubernetes cluster resources into workload rows ([#1705](https://github.com/rshade/finfocus/issues/1705)) ([08236bc](https://github.com/rshade/finfocus/commit/08236bccb41d025723586baa266c2c10b611e365))


### Fixed

* **engine:** report plugin's error instead of 'no cost data available' ([#1701](https://github.com/rshade/finfocus/issues/1701)) ([6619430](https://github.com/rshade/finfocus/commit/66194306bfb9b673cfce69e4cee20382be8afdf1))


### Changed

* **overview:** compute once, render many ([#853](https://github.com/rshade/finfocus/issues/853)) ([#1700](https://github.com/rshade/finfocus/issues/1700)) ([260b45c](https://github.com/rshade/finfocus/commit/260b45ce6515c28c034782c7fb2947eb5ba35fc6))


### Documentation

* **github:** stop pinning versions in Copilot instructions ([#1710](https://github.com/rshade/finfocus/issues/1710)) ([91a226d](https://github.com/rshade/finfocus/commit/91a226d74a931eaa30230ef4252811749c27234b))
* link finfocus-action and its live demo ([#1712](https://github.com/rshade/finfocus/issues/1712)) ([54b046d](https://github.com/rshade/finfocus/commit/54b046d594bf161ee29e682654d3cf2049db5ace))

## [0.4.3](https://github.com/rshade/finfocus/compare/v0.4.2...v0.4.3) (2026-10-05)


### Added

* **cli:** pass include_dismissed on cost recommendations ([890ee39](https://github.com/rshade/finfocus/commit/890ee394161dd0473d7f7516aeb44bbdf1ac0489)), closes [#545](https://github.com/rshade/finfocus/issues/545)
* **registry:** add azure-public plugin ([#1697](https://github.com/rshade/finfocus/issues/1697)) ([61d477c](https://github.com/rshade/finfocus/commit/61d477c21dc6d5f9c0bc4173c57a692712d83c47)), closes [#1685](https://github.com/rshade/finfocus/issues/1685)


### Fixed

* **cli:** plugin inspect resolves versions via registry ([#1694](https://github.com/rshade/finfocus/issues/1694)) ([810ceb7](https://github.com/rshade/finfocus/commit/810ceb7701fdb26a6bad9a3e899195d50409bf2e))
* **cli:** plugin validate prints doubled v in version ([#1695](https://github.com/rshade/finfocus/issues/1695)) ([8cb46b9](https://github.com/rshade/finfocus/commit/8cb46b94ddb8ebfb3e7d89ef456b938d5d3aedb3))
* **engine:** skip scorer-only plugins on cost requests ([b2ec655](https://github.com/rshade/finfocus/commit/b2ec65555fc0cfd9154bb44ba58aa6ebd6b8f93d)), closes [#1687](https://github.com/rshade/finfocus/issues/1687)
* **kubernetes:** decline reason names priced workloads ([#1692](https://github.com/rshade/finfocus/issues/1692)) ([58c07e3](https://github.com/rshade/finfocus/commit/58c07e3848fb55e0f29a236ecbb97a85963b1478))
* **pluginupgrade:** add v0.7.5 hop and guide; golines-format cluster test ([#1699](https://github.com/rshade/finfocus/issues/1699)) ([3b70279](https://github.com/rshade/finfocus/commit/3b70279a8bad451b48b2a0a10430bb7169456547))
* **proto:** collapse nested sku objects in actual-cost tag enrichment ([#1693](https://github.com/rshade/finfocus/issues/1693)) ([a9b0770](https://github.com/rshade/finfocus/commit/a9b07707f6d09b94ef301e6bb132fff26ad7d4a6))


### Documentation

* add multi-plugin walkthrough and fix broken internal links ([d2b651c](https://github.com/rshade/finfocus/commit/d2b651c03c775ea7b4e722d8b8b6760f75c8c949))
* point README directory links at tree/main and clarify EKS control-plane row ([8ce2814](https://github.com/rshade/finfocus/commit/8ce281422bfb7fc773184f382b1990cf59bd66a5))
* stop committing generated root-doc copies and link the roadmap page to ROADMAP.md ([054e857](https://github.com/rshade/finfocus/commit/054e857e7087c77dcb49e14db52e40aa22aa9c03))

## [0.4.2](https://github.com/rshade/finfocus/compare/v0.4.1...v0.4.2) (2026-10-04)


### Added

* **engine:** send redacted resource attributes to plugins ([128cb75](https://github.com/rshade/finfocus/commit/128cb759f2641b6d7354af3776ae0f810aac19f6)), closes [#1525](https://github.com/rshade/finfocus/issues/1525)
* **engine:** send the resource descriptor on actual cost requests ([#1680](https://github.com/rshade/finfocus/issues/1680)) ([13330a7](https://github.com/rshade/finfocus/commit/13330a736feeece6f2d27d839ccd2baf5e87d493))
* **kubernetes:** price workloads declared in a Pulumi plan ([3bb6c11](https://github.com/rshade/finfocus/commit/3bb6c116b19fa64c95a6281f0b1118d26f5bffbd)), closes [#1525](https://github.com/rshade/finfocus/issues/1525)


### Fixed

* **deps:** update go dependencies ([#1678](https://github.com/rshade/finfocus/issues/1678)) ([02a2525](https://github.com/rshade/finfocus/commit/02a2525732f4b1ffc429325857673804d36c5f7a))
* **engine:** keep credentials and Pulumi secrets out of plugin requests ([a884ec0](https://github.com/rshade/finfocus/commit/a884ec0b5a5811be5d286690bc36bf6b859bf7eb)), closes [#1525](https://github.com/rshade/finfocus/issues/1525)
* **engine:** stop logging omitted attribute values ([52f611b](https://github.com/rshade/finfocus/commit/52f611bd9ed09595c0512cf536d384088531a877)), closes [#1525](https://github.com/rshade/finfocus/issues/1525)
* **registry:** handle releases without assets and honor FINFOCUS_HOME ([156c59e](https://github.com/rshade/finfocus/commit/156c59e26e27d52d39c8b490544a76bd5cd0a52a))
* **release:** keep plugin releases from becoming Latest ([b9fdc2e](https://github.com/rshade/finfocus/commit/b9fdc2e69cf9e73d06a34c5ee158ef1ab954a1ca))

## [0.4.1](https://github.com/rshade/finfocus/compare/v0.4.0...v0.4.1) (2026-10-03)


### Added

* **cli:** add accessibility flags for plain and high-contrast output ([#1627](https://github.com/rshade/finfocus/issues/1627)) ([706c5f3](https://github.com/rshade/finfocus/commit/706c5f37f093c45d84a4fb4c650a12d88282ecbd))
* **cli:** add cost history collect, view, and list ([6b6bafc](https://github.com/rshade/finfocus/commit/6b6bafcf674d78514b49dc0f4481f7faefc53c10)), closes [#549](https://github.com/rshade/finfocus/issues/549)
* **cli:** add plugin upgrade command and agent skill ([#1611](https://github.com/rshade/finfocus/issues/1611)) ([6cdc78d](https://github.com/rshade/finfocus/commit/6cdc78d583e41fc08fb6512bd9839f20fd46c3f0))
* **cli:** add show-breakdown and show-confidence cost flags ([c07648b](https://github.com/rshade/finfocus/commit/c07648bec80e4f2e9bccec8d1c208f565078efdd)), closes [#685](https://github.com/rshade/finfocus/issues/685)
* **cli:** diff cost history snapshots by resource ([3e73990](https://github.com/rshade/finfocus/commit/3e7399036d4734ab7a48eb9315f7b4b73edb0220)), closes [#554](https://github.com/rshade/finfocus/issues/554)
* **cli:** export cost history and show table sparklines ([4bcb8bd](https://github.com/rshade/finfocus/commit/4bcb8bdc356f4a56492575811464e756354d3973)), closes [#551](https://github.com/rshade/finfocus/issues/551)
* **cli:** prune old cost history snapshots ([#1646](https://github.com/rshade/finfocus/issues/1646)) ([f6586e9](https://github.com/rshade/finfocus/commit/f6586e9e34944be3bc842264f34b2de48f1fa86e)), closes [#555](https://github.com/rshade/finfocus/issues/555)
* **cli:** show pricing spec details with cost projected --explain ([2683c2d](https://github.com/rshade/finfocus/commit/2683c2de30a671047acd868d66a1b6186253df00)), closes [#636](https://github.com/rshade/finfocus/issues/636)
* **config:** add configuration validation reports with hints ([9697f3f](https://github.com/rshade/finfocus/commit/9697f3f854ead108d6eef9ced0c221b58fb407b6)), closes [#223](https://github.com/rshade/finfocus/issues/223)
* **engine:** add cost diff view to cost projected command ([967f994](https://github.com/rshade/finfocus/commit/967f9941e6b8251e41099a0eb94eff6b9ae3d3de)), closes [#576](https://github.com/rshade/finfocus/issues/576)
* **engine:** add optional in-memory LRU in front of BoltDB cache ([3e67578](https://github.com/rshade/finfocus/commit/3e67578671226f954859fabbd20815bc4c1cf4e8)), closes [#495](https://github.com/rshade/finfocus/issues/495)
* **engine:** add warning column and OverviewWarning type to overview ([734982d](https://github.com/rshade/finfocus/commit/734982d4b5d904b1f0dc9f409a96f775a6501dbd)), closes [#643](https://github.com/rshade/finfocus/issues/643)
* **engine:** emit nested resource inputs as additive dotted tag keys ([8f425fd](https://github.com/rshade/finfocus/commit/8f425fd25678bb5722bfe404dccb8df537442918)), closes [#1608](https://github.com/rshade/finfocus/issues/1608)
* **engine:** price projected cost from plugin GetPricingSpec before YAML ([7be7116](https://github.com/rshade/finfocus/commit/7be711633fec7140b7af980e286737ba91e15f80)), closes [#638](https://github.com/rshade/finfocus/issues/638)
* **engine:** send referenced resource region and SKU as ref tags ([#1615](https://github.com/rshade/finfocus/issues/1615)) ([c32ed2d](https://github.com/rshade/finfocus/commit/c32ed2d991df478967a38d327d4d61b9569b8d8f)), closes [#1610](https://github.com/rshade/finfocus/issues/1610)
* **plugin:** install agent skills from plugin init and plugin upgrade ([811835d](https://github.com/rshade/finfocus/commit/811835d6893733125fcd10a0f451171ed7e640b6))
* **plugin:** scaffold new plugins on core's finfocus-spec version ([2ec0196](https://github.com/rshade/finfocus/commit/2ec0196dd1dff5c579d0bdd9c1e15c49cd073bb6)), closes [#248](https://github.com/rshade/finfocus/issues/248)
* **skills:** add finfocus-diagnose skill ([#1612](https://github.com/rshade/finfocus/issues/1612)) ([d1f9294](https://github.com/rshade/finfocus/commit/d1f929423c62c523950b42f9139639eca2839732))
* **tui:** show GetPricingSpec discovery in cost estimate ([d20257f](https://github.com/rshade/finfocus/commit/d20257fb5a6d3c00549cc8836076f15151a70504)), closes [#637](https://github.com/rshade/finfocus/issues/637)


### Fixed

* **cli:** accept csv and ndjson cost history export ([85a9b80](https://github.com/rshade/finfocus/commit/85a9b807b5e47828d2585457413081cca9a06cb5)), closes [#551](https://github.com/rshade/finfocus/issues/551)
* **cli:** apply accessibility flags consistently ([0b9c333](https://github.com/rshade/finfocus/commit/0b9c333d3e7e4b1592c042de7f74509d4697f5de)), closes [#1635](https://github.com/rshade/finfocus/issues/1635)
* **engine:** align pricing-spec and Supports with the pricing descriptor ([ad8c5ee](https://github.com/rshade/finfocus/commit/ad8c5ee25b16340b8e909758ba3fda17517149b8)), closes [#1639](https://github.com/rshade/finfocus/issues/1639)
* **engine:** bound pricing-spec calls and key them apart in the cache ([#1651](https://github.com/rshade/finfocus/issues/1651)) ([accdf36](https://github.com/rshade/finfocus/commit/accdf36942b5e29d881ff7898456f60f9ca8ebd9)), closes [#1632](https://github.com/rshade/finfocus/issues/1632)
* **engine:** collapse replacement steps into one cost diff entry ([#1644](https://github.com/rshade/finfocus/issues/1644)) ([e73834c](https://github.com/rshade/finfocus/commit/e73834c569e3bc693f5af5bf3568cd31ca65d9e8)), closes [#1630](https://github.com/rshade/finfocus/issues/1630)
* **engine:** keep per_day on the 30-day billing month ([c7bdf24](https://github.com/rshade/finfocus/commit/c7bdf24887538526fece2048668c93d4a3debcf6))
* **engine:** price cost diff before and after from the same basis ([#1642](https://github.com/rshade/finfocus/issues/1642)) ([f5af066](https://github.com/rshade/finfocus/commit/f5af066d6e8198c3b5d1d7a525540962c2c5d649)), closes [#1629](https://github.com/rshade/finfocus/issues/1629)
* **engine:** price tiered specs as graduated tiers ([1d0e018](https://github.com/rshade/finfocus/commit/1d0e018808264aeef7cf7bb32a9f5357d0529639))
* **engine:** re-key cached projected costs and drop internal rows from the diff ([e9fac54](https://github.com/rshade/finfocus/commit/e9fac5460f53906a09012c4e44667ab562bad466)), closes [#1631](https://github.com/rshade/finfocus/issues/1631)
* follow FORCE_COLOR and Pulumi paging conventions from primary sources ([7b2f109](https://github.com/rshade/finfocus/commit/7b2f1099d2caf238ab0cd530682e220e88c0150c))
* **history:** handle mixed-currency snapshots in cost history ([#1643](https://github.com/rshade/finfocus/issues/1643)) ([86588aa](https://github.com/rshade/finfocus/commit/86588aa84dd796ccdf9353a88cf8381a4841cdda)), closes [#556](https://github.com/rshade/finfocus/issues/556)
* **history:** keep cost history per project and stack ([797912b](https://github.com/rshade/finfocus/commit/797912b88c5e8c045ae17976628613cfe5e0ee63)), closes [#1634](https://github.com/rshade/finfocus/issues/1634)
* **history:** keep paging when a full page repeats a version ([ba3bbae](https://github.com/rshade/finfocus/commit/ba3bbae549e125a8661c65d665ad348dff6376a1))
* **history:** read the full stack history and harden list and view ([af7df94](https://github.com/rshade/finfocus/commit/af7df94941d2eae3de98fe9206af9db59045fa02)), closes [#1637](https://github.com/rshade/finfocus/issues/1637)
* **history:** skip Pulumi provider resources when collecting cost history ([87eb430](https://github.com/rshade/finfocus/commit/87eb4301edef79b628a0bae189b1b9a717ca8335)), closes [#1633](https://github.com/rshade/finfocus/issues/1633)
* **kubernetes:** keep same-named nodes separate across clusters ([e580864](https://github.com/rshade/finfocus/commit/e580864b22566d3105f8365a2b0e8bec5c193432)), closes [#1588](https://github.com/rshade/finfocus/issues/1588)
* **overview:** mark plugin cost failures with the error warning ([dfae16e](https://github.com/rshade/finfocus/commit/dfae16e3ee67a1883940badab991bfc3288f4ffb)), closes [#1636](https://github.com/rshade/finfocus/issues/1636)
* **plugin:** correct the plugin init manifest, spec version, and pricing example ([eae59d0](https://github.com/rshade/finfocus/commit/eae59d03d71bc2c908eceda5b03f00090909d047))
* **plugin:** keep skill install writes inside the plugin directory ([39bde0e](https://github.com/rshade/finfocus/commit/39bde0e2c5ff7007b54623da618b944d537fad5b))
* **plugin:** run the skills CLI outside the plugin directory ([fb20b59](https://github.com/rshade/finfocus/commit/fb20b59dfa8db715ed63a93cd85b42f2b6d48a8d))
* **router:** normalize Pulumi package prefixes to the cloud provider ([b64b28a](https://github.com/rshade/finfocus/commit/b64b28a687d5c70fba8f846b00f65f7716241033)), closes [#1645](https://github.com/rshade/finfocus/issues/1645)


### Changed

* **cli:** thread budget flag overrides without mutating config ([0b005e2](https://github.com/rshade/finfocus/commit/0b005e26e24a8f234c643b52ccf408c47e3b9e8b)), closes [#808](https://github.com/rshade/finfocus/issues/808)


### Documentation

* add CI recipes for cost history collection ([9a14ffe](https://github.com/rshade/finfocus/commit/9a14ffed01716150b6aacfff5b25ef3505201948)), closes [#553](https://github.com/rshade/finfocus/issues/553)
* correct overview docs, note the cost projected output change, fix budget skill ([13629dc](https://github.com/rshade/finfocus/commit/13629dc01a9b578e1209ac403e62e2e5495acf53)), closes [#1638](https://github.com/rshade/finfocus/issues/1638)
* **overview:** document flags, columns, keys, and sample output ([3124e40](https://github.com/rshade/finfocus/commit/3124e407a0843f2c0fb63f3fae7aa311f368ba1c)), closes [#646](https://github.com/rshade/finfocus/issues/646)

## [Unreleased]

### Added

* **cli:** `cost projected --explain` shows plugin `GetPricingSpec` billing
  mode, unit, rate, source, assumptions, and tiers beside each resource.
  The calculated cost is unchanged. JSON and NDJSON include `pricing_spec`
  only when the flag is set. A plugin that does not implement the RPC still
  prints the cost (#636)
* **cli:** `cost history export` writes JSON, CSV, or NDJSON for one stack.
  `--from`, `--to`, and `--provider` filter the series. `cost projected` and
  `cost actual` show a Unicode block sparkline in a Trend column when that
  stack has cost history (#551)
* **docs:** CI recipes record a cost snapshot after deploy with
  `cost history collect --versions 1`. The flag still defaults to `0`,
  which stores every successful checkpoint that is not already saved (#553)
* **cli:** `cost history diff` compares two stored snapshots by resource
  URN. `--from` and `--to` accept a version (`v35`) or a date. `--to`
  defaults to the latest snapshot. `--threshold` hides small monthly
  changes, and `--output json` prints the delta (#554)
* **cli:** `cost history prune` drops snapshots with `--keep` and
  `--older-than`. `--dry-run` prints the plan. The command asks before
  deleting unless `--force` or `--yes`, then compacts the database.
  `cost.history.retention.auto_prune` applies `max_snapshots` and
  `max_age_days` after `collect` (#555)
* **cli:** `cost history view` warns when a range mixes currencies and charts
  the currency with the most snapshots. `--currency` keeps one currency.
  `--strict` fails instead of dropping the others (#556)
* **cli:** `config validate` reports syntax, budget rules, and unknown fields
  with line numbers, hints, and a close-name suggestion. `--file` selects a
  document and `--output json` prints the report. Cost commands stop in
  pre-run when a present config file is invalid. Flat `cost.budgets.amount`
  is warned and not applied; use `cost.budgets.global.amount`. Period stays
  monthly, thresholds stay 0–1000, and amount 0 still disables a scope (#223)
* **cli:** `--no-color`, `--plain`, `--color`, and `--high-contrast` on
  `cost projected`, `cost actual`, `cost recommendations`, and `overview`.
  `FINFOCUS_PLAIN`, `NO_COLOR`, `FORCE_COLOR`, and `FINFOCUS_HIGH_CONTRAST`
  fill flags that were not set. `--plain` and `--no-color` select plain text
  and win over the color flags. `--force-color` remains an alias of `--color`.
  High contrast uses ANSI 46, 226, 196, and 231 on the budget box. Plain
  budget status labels are `[OK]` and `[WARNING]` (#224)
* **engine:** optional in-memory LRU in front of the BoltDB cost cache. Off
  unless `cost.cache.lru_enabled` or `FINFOCUS_CACHE_LRU_ENABLED` is set.
  `lru_max_items` and `FINFOCUS_CACHE_LRU_MAX_ITEMS` default to 256. Writes
  go to disk first, and disk stays the source of truth (#495)
* **cli:** `cost history collect` stores projected costs for each successful
  Pulumi checkpoint, `view` charts them offline, and `list` shows the
  databases (#549)
* **engine:** `cost projected` prices the plan as a diff. Creates and resources
  with no operation show a `$0` before, deletes show a `$0` after, and
  unchanged resources are priced once. `summary.totalMonthly` stays the after
  total. Table output is the diff, and JSON adds `finfocus.diff` plus
  per-resource `operation`, `beforeMonthly`, and `deltaMonthly` (#576)
* **tui:** `cost estimate --interactive` shows billing modes, pricing tiers,
  assumptions, and usage hints from plugin `GetPricingSpec`. A missing spec
  leaves the estimate editable, and the lookup is cached per resource type
  for the session (#637)
* **engine:** price a projected resource from plugin `GetPricingSpec` before
  local YAML when `cost projected --pricing-spec-fallback` or
  `cost.pricing_spec_fallback` is set. The fallback stays off unless one of
  those is set (#638)
* **overview:** add a Warn column to the plain table and the TUI, and a
  `warnings` array on JSON and NDJSON rows. Derived values are `drift`,
  `error`, and `new`. The TUI shows `name+N` when the list does not fit (#643)
* **engine:** pass referenced resource region and SKU to plugins as `ref.*` tags
  resolved from Pulumi `propertyDependencies` (#1610)
* **engine:** emit nested resource inputs as dotted tag keys and include that
  map in the projected-cost cache key (#1608)
* **cli:** add `--show-breakdown` component sub-rows to `cost projected` and
  `cost actual` tables, and `--show-confidence` as an actual-cost table column.
  JSON and NDJSON ignore both flags (#685)

### Fixed

* **kubernetes:** allocate each node by its cluster and its name, so
  same-named nodes in different clusters keep their own cost. The priceable
  id stays the Kubernetes node name. A cluster tag on the priced node selects
  that cluster's usage (#1588)
* **cli:** `cost history export --format csv` and `--format ndjson` run through
  `ax.Execute`. Those values are export documents, so the command keeps them
  before the agent-mode check, which still accepts only `json` and `human` (#551)

### Documentation

* **overview:** document every overview flag, the status-aware Delta column,
  TUI keys including `p`, and a plain-text sample (#646)

## [0.4.0](https://github.com/rshade/finfocus/compare/v0.3.9...v0.4.0) (2026-10-03)


### ⚠ BREAKING CHANGES

* **cli:** input and validation errors now exit 2 with error_code validation_error instead of exit 1 with internal_error.

### Added

* **cli:** add overview --force-color and --no-color ([#1602](https://github.com/rshade/finfocus/issues/1602)) ([210da00](https://github.com/rshade/finfocus/commit/210da0051472d7a3df7049bebd9a4dd58a380ba8)), closes [#641](https://github.com/rshade/finfocus/issues/641)
* **cli:** confirm overview pricing before enrichment ([#1601](https://github.com/rshade/finfocus/issues/1601)) ([3059e3e](https://github.com/rshade/finfocus/commit/3059e3e91a1bacfcf00150e6908293c00d25ec4e)), closes [#642](https://github.com/rshade/finfocus/issues/642)
* **cli:** generate golangci-lint config ([#1603](https://github.com/rshade/finfocus/issues/1603)) ([083fa8f](https://github.com/rshade/finfocus/commit/083fa8f3687aea058c09dd49543ce266ad29b6a0)), closes [#493](https://github.com/rshade/finfocus/issues/493)
* **cli:** implement finfocus cost cluster (SP3) ([#1594](https://github.com/rshade/finfocus/issues/1594)) ([203333d](https://github.com/rshade/finfocus/commit/203333dcae034d8fd43f3e46a5a246410c778838))
* **engine:** surface plugin Supports() decline reasons in placeholder results ([#1579](https://github.com/rshade/finfocus/issues/1579)) ([fd7b257](https://github.com/rshade/finfocus/commit/fd7b25715a6645686eb78af16913834ca23b9918)), closes [#1515](https://github.com/rshade/finfocus/issues/1515)
* **kubernetes:** link workloads to Pulumi URNs ([#1606](https://github.com/rshade/finfocus/issues/1606)) ([0ecdecf](https://github.com/rshade/finfocus/commit/0ecdecfd517a95f5aabd8e611ea738d7b70f622e)), closes [#1527](https://github.com/rshade/finfocus/issues/1527)
* **kubernetes:** price EKS Fargate pods ([#1605](https://github.com/rshade/finfocus/issues/1605)) ([6a46b29](https://github.com/rshade/finfocus/commit/6a46b296cd5195e99dd41820bbb800414b07dccb)), closes [#1532](https://github.com/rshade/finfocus/issues/1532)
* **kubernetes:** share idle and system workload cost ([#1604](https://github.com/rshade/finfocus/issues/1604)) ([9bbe55b](https://github.com/rshade/finfocus/commit/9bbe55b2d8e1ce356b05aeaba2791f201b7ac59a)), closes [#1533](https://github.com/rshade/finfocus/issues/1533)
* **registry:** add jev plugin registry entry ([#1585](https://github.com/rshade/finfocus/issues/1585)) ([b0afa14](https://github.com/rshade/finfocus/commit/b0afa14713fd8a5fa55dda1ea261e47fda2792b0)), closes [#1577](https://github.com/rshade/finfocus/issues/1577)
* **registry:** add kubernetes plugin entry and real Installer.Update test ([#1578](https://github.com/rshade/finfocus/issues/1578)) ([37267b8](https://github.com/rshade/finfocus/commit/37267b8418b53fb8bed2da7e2e9203aa1ef7eadc)), closes [#1534](https://github.com/rshade/finfocus/issues/1534)
* **skills:** add finfocus-budget skill ([#1607](https://github.com/rshade/finfocus/issues/1607)) ([f5a125e](https://github.com/rshade/finfocus/commit/f5a125ed9ff7555733451770a62d2a8b44c0649c)), closes [#914](https://github.com/rshade/finfocus/issues/914)


### Fixed

* **cli:** surface terraform-state gaps and use validation exit codes ([#1596](https://github.com/rshade/finfocus/issues/1596)) ([b862265](https://github.com/rshade/finfocus/commit/b862265a4d878faea43a8dd94f76470190649a1b)), closes [#1506](https://github.com/rshade/finfocus/issues/1506)
* **engine:** truncate decline reasons on UTF-8 boundaries ([#1599](https://github.com/rshade/finfocus/issues/1599)) ([18085f8](https://github.com/rshade/finfocus/commit/18085f847be170d5985e511f77a0f129c7ef3c82)), closes [#1589](https://github.com/rshade/finfocus/issues/1589)
* **plugins/jev:** stop sending recommendation ids and correct Jev docs ([#1593](https://github.com/rshade/finfocus/issues/1593)) ([4cf2f27](https://github.com/rshade/finfocus/commit/4cf2f270576d9a3c4db5a8f700475dc61d8361f2))
* **scoring:** carry action_detail and reasons into scorer requests ([#1583](https://github.com/rshade/finfocus/issues/1583)) ([d1fd730](https://github.com/rshade/finfocus/commit/d1fd730eba198309a17e11725c3fd1d2838204f9)), closes [#1574](https://github.com/rshade/finfocus/issues/1574)


### Changed

* apply intrange and modernize rules to non-test code ([#1591](https://github.com/rshade/finfocus/issues/1591)) ([32d20f5](https://github.com/rshade/finfocus/commit/32d20f533a534bb4da770d9c9538cfd1bcee4766)), closes [#1208](https://github.com/rshade/finfocus/issues/1208)


### Documentation

* **mcp:** remove dead link to the retired finfocus-mcp repo ([#1595](https://github.com/rshade/finfocus/issues/1595)) ([a569c25](https://github.com/rshade/finfocus/commit/a569c257352019a7d9dfb05a7718fca1794d6f42))
* **plugins:** add Jev scorer walkthrough with real output ([#1600](https://github.com/rshade/finfocus/issues/1600)) ([379d2f5](https://github.com/rshade/finfocus/commit/379d2f573bc8c8833849820c01767d1c01cf4475))
* **specs:** convert Kubernetes cost-allocation superpowers docs to Spec Kit ([#1580](https://github.com/rshade/finfocus/issues/1580)) ([a228c7f](https://github.com/rshade/finfocus/commit/a228c7f1f1e88e6dbaa8cc494e74f56118e24ad7)), closes [#1523](https://github.com/rshade/finfocus/issues/1523)

## [0.3.9](https://github.com/rshade/finfocus/compare/v0.3.8...v0.3.9) (2026-09-30)


### Added

* **plugins/jev:** add Jev-backed RecommendationScorerService plugin ([#1573](https://github.com/rshade/finfocus/issues/1573)) ([97822ef](https://github.com/rshade/finfocus/commit/97822ef1a6390bc5054affb721355f310dd102ed)), closes [#1570](https://github.com/rshade/finfocus/issues/1570)
* **recommendations:** retain full records, fix cache key, add optional scoring ([#1572](https://github.com/rshade/finfocus/issues/1572)) ([a0c036c](https://github.com/rshade/finfocus/commit/a0c036c86f8a51c5ad54e1037de9d2843cd514e7)), closes [#1569](https://github.com/rshade/finfocus/issues/1569)


### Fixed

* **ci:** run the plugin asset script through bash ([9fe84e6](https://github.com/rshade/finfocus/commit/9fe84e699e54b5784833d76964ef240c01fa8de2))
* **deps:** update go dependencies ([#1553](https://github.com/rshade/finfocus/issues/1553)) ([a6c9458](https://github.com/rshade/finfocus/commit/a6c945836fb2ddec8b911562132fbea71ce9fa6b))
* **lint:** resolve govet shadow and testifylint float-compare findings ([#1571](https://github.com/rshade/finfocus/issues/1571)) ([769abff](https://github.com/rshade/finfocus/commit/769abff1cc090d1df8fd7188a0443fb6dcfc69e4))


### Changed

* normalize domain constants flagged by goconst ([#1204](https://github.com/rshade/finfocus/issues/1204)) ([#1559](https://github.com/rshade/finfocus/issues/1559)) ([c697792](https://github.com/rshade/finfocus/commit/c697792d8f89558a86882235de50ad1e091ab374))
* **test:** migrate mock plugin gRPC helpers off deprecated DialContext ([#1213](https://github.com/rshade/finfocus/issues/1213)) ([#1561](https://github.com/rshade/finfocus/issues/1561)) ([02d478b](https://github.com/rshade/finfocus/commit/02d478b5ad1756a34fb8e867119f77b176a20327))
* **test:** split high-complexity tests flagged by gocognit ([#1199](https://github.com/rshade/finfocus/issues/1199)) ([#1568](https://github.com/rshade/finfocus/issues/1568)) ([61de48e](https://github.com/rshade/finfocus/commit/61de48eaaf99064bd95415b6da6245098033f03a))


### Documentation

* add stdlib doc links for godoclint ([#1211](https://github.com/rshade/finfocus/issues/1211)) ([0e7fdc3](https://github.com/rshade/finfocus/commit/0e7fdc347d0d37fb222d29ab34c328e5552f6359))
* committing roadmap 0928 ([80e8a91](https://github.com/rshade/finfocus/commit/80e8a91936bae865a64e5bda236d776ec79cdc9d))

## [0.3.8](https://github.com/rshade/finfocus/compare/v0.3.7...v0.3.8) (2026-09-28)


### Added

* **registry:** install and update monorepo plugins by tag prefix ([c588699](https://github.com/rshade/finfocus/commit/c588699c2724ec4926694f870ffcb3da3a513157))


### Fixed

* **engine:** send provider, region, and SKU in plugin Supports checks ([952c01f](https://github.com/rshade/finfocus/commit/952c01f22f8e7062b2b9a0288a6a0d867902b62f))
* **release:** bootstrap the kubernetes component's release history ([4c75d49](https://github.com/rshade/finfocus/commit/4c75d4904bd284220070a54330221ea89aca3c4e))


### Documentation

* **plans:** add Kubernetes cost allocation design, plans, and issue drafts ([162268d](https://github.com/rshade/finfocus/commit/162268d14554a73d624d7405347b9d9b9b861619))
* **roadmap:** add Kubernetes cost allocation follow-ups ([e1497cb](https://github.com/rshade/finfocus/commit/e1497cbcd357be4d189d7f9609b84f4d7b99982c))

## [0.3.7](https://github.com/rshade/finfocus/compare/v0.3.6...v0.3.7) (2026-09-23)


### Added

* add --terraform-state flag to cost actual ([eed9bb5](https://github.com/rshade/finfocus/commit/eed9bb57d02930ba9a793c4e060a63c5152b826e))
* add --terraform-state flag to cost projected ([832765a](https://github.com/rshade/finfocus/commit/832765a2afc103cbdc2aabceaffd1899731e41ae))
* add resolve_types cache bucket for type resolution results ([dfe4271](https://github.com/rshade/finfocus/commit/dfe4271a291352327bad19c4ea59be09b7a453f0))
* add terraform resource mapper ([ded0444](https://github.com/rshade/finfocus/commit/ded0444eb3d3bb4eeebae6c265db455e9682b22d))
* add terraform state ingestion (--terraform-state) ([a4ea717](https://github.com/rshade/finfocus/commit/a4ea717c15d5034ccf6eac78c8e63d7dedad9f80))
* add terraform state v4 parser ([e96dec4](https://github.com/rshade/finfocus/commit/e96dec4dd482da934fa70e3ecc5cd7920a4862c0))
* **cli:** add generation-control flags to plugin init ([f91684c](https://github.com/rshade/finfocus/commit/f91684ce9beec07d9a3e7d05824e99ebed781653)), closes [#461](https://github.com/rshade/finfocus/issues/461)
* **cli:** add GetPluginInfo and Supports to plugin init calculator template ([c7e3ff9](https://github.com/rshade/finfocus/commit/c7e3ff9903b3aecef5a9375490871b5fe88c3d63)), closes [#458](https://github.com/rshade/finfocus/issues/458)
* **cli:** add health endpoint to generated plugin main.go ([e7522ec](https://github.com/rshade/finfocus/commit/e7522ecd2410911b683c1d2dd6581f56aa159ad8)), closes [#459](https://github.com/rshade/finfocus/issues/459)
* **cli:** enhance generated plugin Makefile targets ([3ffb85d](https://github.com/rshade/finfocus/commit/3ffb85dfaa9d17fc81e67993e37a305a8a1eff95)), closes [#460](https://github.com/rshade/finfocus/issues/460)
* **cli:** generate Docker support files in plugin init ([#1476](https://github.com/rshade/finfocus/issues/1476)) ([25e04ff](https://github.com/rshade/finfocus/commit/25e04ff0f19eee0699614a5a571869a2a8f3d094)), closes [#456](https://github.com/rshade/finfocus/issues/456)
* **cli:** generate docs templates in plugin init ([f0cade2](https://github.com/rshade/finfocus/commit/f0cade20eea3fd1328302243f9c603a8ad3e8b28)), closes [#457](https://github.com/rshade/finfocus/issues/457)
* **cli:** generate standardized GitHub workflows in plugin init ([07dbcfa](https://github.com/rshade/finfocus/commit/07dbcfa261a5ac43d62eebc9c8066d7645f44319)), closes [#462](https://github.com/rshade/finfocus/issues/462)
* **cli:** plugin init generation flags, health endpoint, docs, workflows ([698b669](https://github.com/rshade/finfocus/commit/698b669496b9375a11abcb727890f116927d326b))
* **engine:** cap per-chunk batch timeout by parent deadline ([65c0317](https://github.com/rshade/finfocus/commit/65c0317460d294ed88028b56e9267b1398613acc)), closes [#979](https://github.com/rshade/finfocus/issues/979)
* expose ResolveResourceTypes on the internal cost source client ([6da7f60](https://github.com/rshade/finfocus/commit/6da7f60357697240b3ea58e1a47e315b6634ea40))
* extract provider from terraform-style type strings ([80cfa3c](https://github.com/rshade/finfocus/commit/80cfa3ce11880d1a8848356dcbdc0eb1d8cf59a6))
* resolve terraform resource types via plugins with cache and fallback ([4eef66d](https://github.com/rshade/finfocus/commit/4eef66dde557e33aac2b276409d83d8c118e04a6))


### Fixed

* add ResolveResourceTypes to CostSourceClient test mocks ([1b835e8](https://github.com/rshade/finfocus/commit/1b835e880217de720696a49fb4f6211c4d4cfc87))
* apply terraform type resolution after filtering in cost actual ([e0479ce](https://github.com/rshade/finfocus/commit/e0479cef50de4495479998d0bb05ac05bef7cae8))
* **cli,pulumi:** cli-history tags group ([#956](https://github.com/rshade/finfocus/issues/956)-[#961](https://github.com/rshade/finfocus/issues/961)) ([19c871e](https://github.com/rshade/finfocus/commit/19c871ec084c8cfb78f038c680699b88237f8d7e))
* **cli:** address CodeRabbit review findings and unblock red CI on main ([#1469](https://github.com/rshade/finfocus/issues/1469)) ([d1b67c9](https://github.com/rshade/finfocus/commit/d1b67c94c52d329da888432eacfea4e6224aa0a4))
* clone properties map when applying terraform property mappings ([8de98a9](https://github.com/rshade/finfocus/commit/8de98a932facdf6371f480dabc4040e6b29ca143))
* **deps:** pin google.golang.org/grpc to v1.83.2 for GO-2026-6443 ([1140a03](https://github.com/rshade/finfocus/commit/1140a0311a28a8bacf7fa8de1cf82b065fe6b330)), closes [#1506](https://github.com/rshade/finfocus/issues/1506)
* **deps:** update dependency @astrojs/starlight to ^0.42.0 ([#1496](https://github.com/rshade/finfocus/issues/1496)) ([190c5b1](https://github.com/rshade/finfocus/commit/190c5b132f06b0a8564332b75b46c45a0724418d))
* **deps:** update dependency mermaid to v12 ([#1504](https://github.com/rshade/finfocus/issues/1504)) ([97f2c02](https://github.com/rshade/finfocus/commit/97f2c02ac6751e1da736cc21cfb6198c6b9f35dc))
* **deps:** update dependency sharp to ^0.35.0 ([#1497](https://github.com/rshade/finfocus/issues/1497)) ([3c8a3f1](https://github.com/rshade/finfocus/commit/3c8a3f11ace0398a7acb89ea084953837e366d3e))
* **deps:** update go dependencies ([#1498](https://github.com/rshade/finfocus/issues/1498)) ([558ea22](https://github.com/rshade/finfocus/commit/558ea22e02520576c9c45d89deeeaa2470c42218))
* **engine:** batch cost mapper fields, re-chunked tail, per-chunk timeout ([dc2468e](https://github.com/rshade/finfocus/commit/dc2468e7358fb8afa028e8a47f23512bc4b9e0e8))
* **engine:** group terraform resource types by provider prefix ([90fe595](https://github.com/rshade/finfocus/commit/90fe5952043a1e3a9f2eb5ec0cbbaefff09b18ca)), closes [#1506](https://github.com/rshade/finfocus/issues/1506)
* **engine:** populate rate fields in batch actual cost mapper ([321f343](https://github.com/rshade/finfocus/commit/321f343e424e958d76c111e062b85634b42576ec)), closes [#974](https://github.com/rshade/finfocus/issues/974)
* **engine:** process re-chunked tail in executeBatchForPlugin ([b262b37](https://github.com/rshade/finfocus/commit/b262b37b2e8de1b9d72d9fab012ba9d11d112ff4)), closes [#978](https://github.com/rshade/finfocus/issues/978)
* **history:** harden stack detection, retention config, and batch timeouts ([#1474](https://github.com/rshade/finfocus/issues/1474)) ([e5fe5c4](https://github.com/rshade/finfocus/commit/e5fe5c46c1248902c30b113b2caa1d2b9d118c40))
* **history:** history store fixes — tag timestamp merge, retention regression test ([e068159](https://github.com/rshade/finfocus/commit/e06815958a187c92b7b296786f3fdfb0941e0b93))
* **history:** merge tag timestamps instead of overwriting in upsertTags ([d2d4588](https://github.com/rshade/finfocus/commit/d2d4588821ce445988cd7fb2498c983c0eb64a6f)), closes [#964](https://github.com/rshade/finfocus/issues/964)
* honor property_mappings for camelCased terraform properties ([3237d8d](https://github.com/rshade/finfocus/commit/3237d8d449435808dc4aba48946c58683fa50c3d))
* **pluginhost:** stop plugins outliving Core and holding inherited pipes ([#1231](https://github.com/rshade/finfocus/issues/1231)) ([#1478](https://github.com/rshade/finfocus/issues/1478)) ([e28b6d0](https://github.com/rshade/finfocus/commit/e28b6d0c40c9cea4bcc6033cc4b00669ba16f774))
* **pulumi:** only ignore missing-file errors in GetProjectName ([1c0c54f](https://github.com/rshade/finfocus/commit/1c0c54f09ee90863b25b56d146412ba05ee64984)), closes [#961](https://github.com/rshade/finfocus/issues/961)
* reimplement plugin installer lock for Windows reliability ([487bec4](https://github.com/rshade/finfocus/commit/487bec4fbe0e121a9e9a0fcf9929f8043e138037))
* reimplement plugin installer lock for Windows reliability ([91f4b64](https://github.com/rshade/finfocus/commit/91f4b6482b587b7aec6fae19e8edfe00db19e398)), closes [#573](https://github.com/rshade/finfocus/issues/573)
* resolve golangci-lint findings in terraform state ingestion code ([d6f66e0](https://github.com/rshade/finfocus/commit/d6f66e007a844a38a3256342364822afb1372c9f))
* resolve nightly test failures from 2026-06-08 run ([fcf7b27](https://github.com/rshade/finfocus/commit/fcf7b278b362aaa3a10ef6a9b3efc50386816302))
* resolve nightly test failures from 2026-06-08 run ([58926be](https://github.com/rshade/finfocus/commit/58926be7682de186501292816fc28ab74fa07d68)), closes [#1247](https://github.com/rshade/finfocus/issues/1247)


### Changed

* clean up terraform state loading and type resolution ([4c23da3](https://github.com/rshade/finfocus/commit/4c23da3f1bb6ee782b74f327a5a0eeb3e32c9fd3))


### Documentation

* document --terraform-state flag and retire superseded tf design docs ([7ffa281](https://github.com/rshade/finfocus/commit/7ffa281e1a4eceb00345afca07384971823fefc1))
* document ActualCostData and ResourceError protobuf messages ([e2287f3](https://github.com/rshade/finfocus/commit/e2287f361801bbaee3bb69022c8e38942a06e09d))
* document ActualCostData and ResourceError protobuf messages ([6ce7434](https://github.com/rshade/finfocus/commit/6ce7434749e6fc8e4d8fba1f1d69b5f4bcd98438)), closes [#977](https://github.com/rshade/finfocus/issues/977)
* fix markdownlint MD032 in finfocus-spec-changes.md ([18883a7](https://github.com/rshade/finfocus/commit/18883a7414350d1035f6bd5258fb5ef1e017d5d5))

## [0.3.6](https://github.com/rshade/finfocus/compare/v0.3.5...v0.3.6) (2026-07-23)


### Added

* **engine:** add per-resource validation to batch cost requests ([#983](https://github.com/rshade/finfocus/issues/983)) ([ee2d1b2](https://github.com/rshade/finfocus/commit/ee2d1b2dadfa734e16e3556008a04304dacafcdf))
* **engine:** add resource history store with BoltDB persistence ([#942](https://github.com/rshade/finfocus/issues/942)) ([82b1c75](https://github.com/rshade/finfocus/commit/82b1c75db3156e537f732efe8cdcbc7450843206))
* **engine:** implement BatchCost RPC consumer for multi-resource que… ([#969](https://github.com/rshade/finfocus/issues/969)) ([176b470](https://github.com/rshade/finfocus/commit/176b4707caf850bb0842eb9557f5723ef7192a96))
* **engine:** implement EstimateCost RPC consumer ([#941](https://github.com/rshade/finfocus/issues/941)) ([e5ce12f](https://github.com/rshade/finfocus/commit/e5ce12fd47e987ddb312000c3705659ea6f0dd63)), closes [#847](https://github.com/rshade/finfocus/issues/847)


### Fixed

* adding logo-readme.png ([#945](https://github.com/rshade/finfocus/issues/945)) ([c24123e](https://github.com/rshade/finfocus/commit/c24123e9ba94aa65fa47d973e43a530c55fa2ad7))
* **ci:** stabilize chronically failing nightly test suite ([#1234](https://github.com/rshade/finfocus/issues/1234)) ([c135893](https://github.com/rshade/finfocus/commit/c1358937d564e73f9ffefaa4a20b947e453e3681)), closes [#1227](https://github.com/rshade/finfocus/issues/1227)
* **deps:** update go dependencies ([#1034](https://github.com/rshade/finfocus/issues/1034)) ([fb78b4c](https://github.com/rshade/finfocus/commit/fb78b4c3227e825930d75b2d239c6d8c4eeea594))
* **deps:** update go dependencies ([#1324](https://github.com/rshade/finfocus/issues/1324)) ([f2ee805](https://github.com/rshade/finfocus/commit/f2ee8050717dcf86c9bf6705d34ad5a09b301de6))
* **deps:** update go dependencies ([#1343](https://github.com/rshade/finfocus/issues/1343)) ([05fb450](https://github.com/rshade/finfocus/commit/05fb45047fbda3c5802b4249fb07e48763585a3e))
* **deps:** update go dependencies ([#946](https://github.com/rshade/finfocus/issues/946)) ([b70ee13](https://github.com/rshade/finfocus/commit/b70ee133332096cdbd527d895572043a9650b050))
* **deps:** update module golang.org/x/term to v0.42.0 ([#1006](https://github.com/rshade/finfocus/issues/1006)) ([90df589](https://github.com/rshade/finfocus/commit/90df589144e70985518de0774838995fae63f77c))
* **docs:** render homepage cards as Starlight components ([#952](https://github.com/rshade/finfocus/issues/952)) ([235c45d](https://github.com/rshade/finfocus/commit/235c45d4f951e1f8310edc7be87be75ed04a3467))
* **engine:** preserve original property types in mergePropertiesWithOverrides ([#989](https://github.com/rshade/finfocus/issues/989)) ([e3383e6](https://github.com/rshade/finfocus/commit/e3383e6c6be608682b402766c5c7ec8e2cd36867)), closes [#971](https://github.com/rshade/finfocus/issues/971)
* **history:** capture analyzer resource properties and extract tags i… ([#981](https://github.com/rshade/finfocus/issues/981)) ([fb48776](https://github.com/rshade/finfocus/commit/fb48776dde4462c4f1d7132f3d351613b79a7c07))
* **history:** fix double-prefixing in StackContext.Hash ([#988](https://github.com/rshade/finfocus/issues/988)) ([022c8b8](https://github.com/rshade/finfocus/commit/022c8b890d3c7e75dc073b6f751ad1bcb353c298)), closes [#966](https://github.com/rshade/finfocus/issues/966)


### Documentation

* amend constitution to v1.7.0 (optional persistence model) ([#936](https://github.com/rshade/finfocus/issues/936)) ([764cf4d](https://github.com/rshade/finfocus/commit/764cf4da48bf1a36f26f74811bf1e1fbc164e09d))
* **contributing:** document 11 agentic workflows added in [#1037](https://github.com/rshade/finfocus/issues/1037) ([#1043](https://github.com/rshade/finfocus/issues/1043)) ([de6a18d](https://github.com/rshade/finfocus/commit/de6a18dbdcf60f7cd9a2287e9a885ae4626b65d4))
* **site:** migrate documentation from jekyll to astro starlight ([#944](https://github.com/rshade/finfocus/issues/944)) ([64926ab](https://github.com/rshade/finfocus/commit/64926ab2282051502bf554044f491765abd3ee0f))
* sync roadmap and update E2E guide for 2026-06-08 ([#1253](https://github.com/rshade/finfocus/issues/1253)) ([b04a9e2](https://github.com/rshade/finfocus/commit/b04a9e2312226726735c51c418b112f2dd83916a))
* update Docker Go build image version to 1.26.3 ([#1117](https://github.com/rshade/finfocus/issues/1117)) ([afec367](https://github.com/rshade/finfocus/commit/afec367746f5fc260c086e43f104642699cf623e))
* update Go toolchain version to 1.26.3 in examples ([#1114](https://github.com/rshade/finfocus/issues/1114)) ([79b6b43](https://github.com/rshade/finfocus/commit/79b6b43aef57f97b150199dd03da0ae4ba59b823))
* update sitemap ([#1295](https://github.com/rshade/finfocus/issues/1295)) ([3cc9421](https://github.com/rshade/finfocus/commit/3cc9421e3b746543140d990592ffdcbb7472152d))

## [0.3.5](https://github.com/rshade/finfocus/compare/v0.3.4...v0.3.5) (2026-03-31)


### Added

* **skills:** add agent skills for install, analyzer-setup, and routing ([#915](https://github.com/rshade/finfocus/issues/915)) ([7ac01d4](https://github.com/rshade/finfocus/commit/7ac01d48a83b329f7d1e21a51581ecdc3aa5b198)), closes [#909](https://github.com/rshade/finfocus/issues/909) [#910](https://github.com/rshade/finfocus/issues/910) [#912](https://github.com/rshade/finfocus/issues/912)


### Fixed

* **deps:** update go dependencies ([#927](https://github.com/rshade/finfocus/issues/927)) ([0ffa540](https://github.com/rshade/finfocus/commit/0ffa540219fcb9c68f693d1da9194cc2cc5078f2))


### Performance

* **cli:** add --state-only flag to skip pulumi preview ([#933](https://github.com/rshade/finfocus/issues/933)) ([2c27c39](https://github.com/rshade/finfocus/commit/2c27c39db2b52d3e73d3d8e4b8f5c2ec72ba9053)), closes [#690](https://github.com/rshade/finfocus/issues/690)


### Documentation

* clarify budget status visibility in overview output modes ([#932](https://github.com/rshade/finfocus/issues/932)) ([6fc93b3](https://github.com/rshade/finfocus/commit/6fc93b3953cccaffdb1efc7bb310f0a70ab1b53b)), closes [#855](https://github.com/rshade/finfocus/issues/855)

## [0.3.4](https://github.com/rshade/finfocus/compare/v0.3.3...v0.3.4) (2026-03-26)


### Added

* **cache:** consume expires_at caching hints from plugin cost responses ([#893](https://github.com/rshade/finfocus/issues/893)) ([b3979b8](https://github.com/rshade/finfocus/commit/b3979b8edec2a289476e6c3ead475f58b0514a7b))
* **router:** add BatchCost feature to capability routing ([#859](https://github.com/rshade/finfocus/issues/859)) ([648a11c](https://github.com/rshade/finfocus/commit/648a11c5844520feb8a0e41451c1982dd6aced24)), closes [#848](https://github.com/rshade/finfocus/issues/848)


### Fixed

* **cli:** preserve file sink on --debug and support qualified stack names ([#857](https://github.com/rshade/finfocus/issues/857)) ([c664f40](https://github.com/rshade/finfocus/commit/c664f404330abeff03634d5e15980b892e5d67a5))
* **deps:** update go dependencies ([#871](https://github.com/rshade/finfocus/issues/871)) ([07dd143](https://github.com/rshade/finfocus/commit/07dd1436956e80accc47f7812d5dfd21495bd458))
* **deps:** update go dependencies ([#884](https://github.com/rshade/finfocus/issues/884)) ([ce794c4](https://github.com/rshade/finfocus/commit/ce794c4baf6dfbc73e0b588cf6d08d9fccd98c13))


### Documentation

* update README badges, SEO metadata, and version references to v0.3.3 ([#907](https://github.com/rshade/finfocus/issues/907)) ([e9bc3c0](https://github.com/rshade/finfocus/commit/e9bc3c011fe49a895bbf1fa5bccf989f6112f30e))

## [0.3.3](https://github.com/rshade/finfocus/compare/v0.3.2...v0.3.3) (2026-03-03)


### Added

* **cli:** add config routes list and config routes test commands ([#840](https://github.com/rshade/finfocus/issues/840)) ([fa07e73](https://github.com/rshade/finfocus/commit/fa07e732cdefb27179b213b10a4f518d64f35198))
* **deps:** upgrade charmbracelet dependencies to v2 ([#843](https://github.com/rshade/finfocus/issues/843)) ([a1b8a97](https://github.com/rshade/finfocus/commit/a1b8a9758653dcd7dbab6dd1f56dc04d69e893af)), closes [#827](https://github.com/rshade/finfocus/issues/827)
* **tui:** show property changes in overview detail view ([#852](https://github.com/rshade/finfocus/issues/852)) ([ce24612](https://github.com/rshade/finfocus/commit/ce246122f810fbc910d814c51dcbd50ea8a57b6d))


### Fixed

* **deps:** update module github.com/pulumi/pulumi/sdk/v3 to v3.224.0 ([#838](https://github.com/rshade/finfocus/issues/838)) ([d60afce](https://github.com/rshade/finfocus/commit/d60afce5d45c19079a37a0788b5451ffd9a2d11b))
* **deps:** update module github.com/rshade/finfocus-spec to v0.5.7 ([#849](https://github.com/rshade/finfocus/issues/849)) ([e0713cd](https://github.com/rshade/finfocus/commit/e0713cdd00a2f1e859076e094c75a38d4b0f3407))

## [0.3.2](https://github.com/rshade/finfocus/compare/v0.3.1...v0.3.2) (2026-02-28)


### Added

* **analyzer:** add check command, setup and stack summary ([#819](https://github.com/rshade/finfocus/issues/819)) ([353d2fa](https://github.com/rshade/finfocus/commit/353d2fa40ea0e75704dacfa5ab988dd50bc5fa86))
* **cli:** add short flags (-s, -f, -a) to overview command ([#836](https://github.com/rshade/finfocus/issues/836)) ([486125b](https://github.com/rshade/finfocus/commit/486125b127aea628c24dc9628ac937a1abb45a96)), closes [#644](https://github.com/rshade/finfocus/issues/644)
* **cli:** wire BoltDB cache into overview command ([#798](https://github.com/rshade/finfocus/issues/798)) ([4e75cd3](https://github.com/rshade/finfocus/commit/4e75cd3d961410cd74c2c0ab48f46204aea91cc5)), closes [#745](https://github.com/rshade/finfocus/issues/745)
* **overview:** display budget status and health in overview command ([#806](https://github.com/rshade/finfocus/issues/806)) ([a2565f7](https://github.com/rshade/finfocus/commit/a2565f7e82d5f5539ac5bcb6a8a6508b8f00f684))
* **overview:** state-first loading, splash screen, context-aware root ([410df5c](https://github.com/rshade/finfocus/commit/410df5ca9865234fe372b6451e839389719d923a)), closes [#728](https://github.com/rshade/finfocus/issues/728)
* **overview:** state-first loading, splash screen, context-aware root ([#730](https://github.com/rshade/finfocus/issues/730)) ([a63ef5e](https://github.com/rshade/finfocus/commit/a63ef5e6fa3a775293bde1fb3c0c76e99ebabc74))
* **pulumi:** recognize .tsx, .jsx, and go.work as Pulumi source files ([#799](https://github.com/rshade/finfocus/issues/799)) ([4917712](https://github.com/rshade/finfocus/commit/49177128bb6c8e143c56afd140c14f04980c355a)), closes [#787](https://github.com/rshade/finfocus/issues/787)
* **tui:** make table separator line extend to terminal width ([#828](https://github.com/rshade/finfocus/issues/828)) ([cd1fa7c](https://github.com/rshade/finfocus/commit/cd1fa7c88afd81a03bca4ae81a78ad47d002ede7)), closes [#718](https://github.com/rshade/finfocus/issues/718)
* **tui:** use lipgloss styles in renderInitializingView ([#729](https://github.com/rshade/finfocus/issues/729)) ([930e53f](https://github.com/rshade/finfocus/commit/930e53f8d3844e50593758b7d4691faea434f3ce)), closes [#719](https://github.com/rshade/finfocus/issues/719)


### Fixed

* **analyzer:** eliminate duplicate ResolvePolicyPackDir call in RunChecks ([#823](https://github.com/rshade/finfocus/issues/823)) ([a12cb8a](https://github.com/rshade/finfocus/commit/a12cb8accbf72ab25a3e39d6feea0c13c2d6354d)), closes [#822](https://github.com/rshade/finfocus/issues/822)
* batch bug fixes for [#723](https://github.com/rshade/finfocus/issues/723), [#747](https://github.com/rshade/finfocus/issues/747), [#748](https://github.com/rshade/finfocus/issues/748), [#749](https://github.com/rshade/finfocus/issues/749), [#750](https://github.com/rshade/finfocus/issues/750), [#751](https://github.com/rshade/finfocus/issues/751), [#752](https://github.com/rshade/finfocus/issues/752), [#753](https://github.com/rshade/finfocus/issues/753) ([#792](https://github.com/rshade/finfocus/issues/792)) ([e62b00f](https://github.com/rshade/finfocus/commit/e62b00fd4f60409df173750911f731158b48bfdb))
* **cli:** isolate CLI tests from real ~/.finfocus config and plugins ([#816](https://github.com/rshade/finfocus/issues/816)) ([d04da71](https://github.com/rshade/finfocus/commit/d04da71a56317e917c493656e82712395ebdf3c0)), closes [#809](https://github.com/rshade/finfocus/issues/809)
* **cli:** thread passphrase via subprocess env, not process-wide os.Setenv ([#770](https://github.com/rshade/finfocus/issues/770)) ([fb30a33](https://github.com/rshade/finfocus/commit/fb30a33d6d10c58c9ee3a9204d321f5e4810c5c0)), closes [#761](https://github.com/rshade/finfocus/issues/761) [#763](https://github.com/rshade/finfocus/issues/763) [#764](https://github.com/rshade/finfocus/issues/764)
* **cli:** track enriched row count incrementally for accurate audit ([#830](https://github.com/rshade/finfocus/issues/830)) ([d33018b](https://github.com/rshade/finfocus/commit/d33018bcad398696b145b028fbbbe03c2bffdea6)), closes [#720](https://github.com/rshade/finfocus/issues/720)
* **cli:** wait for enrichment goroutine before plugin cleanup in overview ([#813](https://github.com/rshade/finfocus/issues/813)) ([178d5e2](https://github.com/rshade/finfocus/commit/178d5e217fd56b06e289cb1cb96eceec82019c15)), closes [#716](https://github.com/rshade/finfocus/issues/716)
* **deps:** update module github.com/pulumi/pulumi/sdk/v3 to v3.223.0 ([#779](https://github.com/rshade/finfocus/issues/779)) ([316a2f9](https://github.com/rshade/finfocus/commit/316a2f9faaf9a531699a35aa45a16c25d089738d))
* disable store on compact() reopen failure to prevent panic ([#817](https://github.com/rshade/finfocus/issues/817)) ([ef86d8e](https://github.com/rshade/finfocus/commit/ef86d8e3c74e30b57796fe356da787bb1dd3c5a5))
* **engine:** handle context.Canceled and context.DeadlineExceeded in classifyError ([#826](https://github.com/rshade/finfocus/issues/826)) ([05b30de](https://github.com/rshade/finfocus/commit/05b30dee08164cb471ce93bc65f3b22b35ee33e2)), closes [#726](https://github.com/rshade/finfocus/issues/726)
* fixing review issues ([11bcf4f](https://github.com/rshade/finfocus/commit/11bcf4f4dcee0d400dbed290ce42c36b98883e71))
* **logging:** add .Ctx(ctx) to log calls in changedetect.go ([#769](https://github.com/rshade/finfocus/issues/769)) ([ed39ee8](https://github.com/rshade/finfocus/commit/ed39ee87c6d9dc337c5ce1a62412893b8ad83023)), closes [#765](https://github.com/rshade/finfocus/issues/765)
* **overview:** correct drift extrapolation for mid-month resources ([#832](https://github.com/rshade/finfocus/issues/832)) ([fcd5530](https://github.com/rshade/finfocus/commit/fcd55307ac66451dd55948b217e8b1937186e5e7)), closes [#760](https://github.com/rshade/finfocus/issues/760)
* **recorder:** implement GetPricingSpec and EstimateCost methods ([#834](https://github.com/rshade/finfocus/issues/834)) ([1d0b889](https://github.com/rshade/finfocus/commit/1d0b889ac9559cf3848b342a741d1d31e6a90cde)), closes [#734](https://github.com/rshade/finfocus/issues/734)
* respect --yes flag when change detection fails in overview TUI ([#803](https://github.com/rshade/finfocus/issues/803)) ([9cc333d](https://github.com/rshade/finfocus/commit/9cc333dbaef5a2a96cc253b7331493133c4198d2)), closes [#762](https://github.com/rshade/finfocus/issues/762)
* review issues ([#767](https://github.com/rshade/finfocus/issues/767)) ([4763af2](https://github.com/rshade/finfocus/commit/4763af2d948d6a5bb86333b4c5d819b83832ab07))
* **test:** remove duplicate nil-map test and grant Claude push access ([#796](https://github.com/rshade/finfocus/issues/796)) ([0adeb1c](https://github.com/rshade/finfocus/commit/0adeb1c345d40ebb44bd6f2711d0987798acc53e)), closes [#789](https://github.com/rshade/finfocus/issues/789)
* **tui:** add state guards for init-only messages in overview model ([#829](https://github.com/rshade/finfocus/issues/829)) ([77105ac](https://github.com/rshade/finfocus/commit/77105ac026b9cfe17dab4c9a6eeb54496ab5d6b9))
* **tui:** widen Recs column to show N(-M) dismissed format ([6262b55](https://github.com/rshade/finfocus/commit/6262b555aff81ff7f33a3725910cc6d3aa1145c5))
* **tui:** widen Recs column to show N(-M) dismissed format ([887995b](https://github.com/rshade/finfocus/commit/887995b85824401a9c448a92a650544695f4f2a9)), closes [#766](https://github.com/rshade/finfocus/issues/766)
* use presence-based check for FINFOCUS_HIDE_ALIAS_HINT ([#802](https://github.com/rshade/finfocus/issues/802)) ([2e45dd2](https://github.com/rshade/finfocus/commit/2e45dd2b6aab94df4554d8c22aeaf57382d88d65)), closes [#783](https://github.com/rshade/finfocus/issues/783)


### Performance

* **engine:** parallelize per-row enrichment sub-calls ([#727](https://github.com/rshade/finfocus/issues/727)) ([2acbefb](https://github.com/rshade/finfocus/commit/2acbefb55eebdf1a0e03f1bc440628022c6f73c1))


### Changed

* **cli:** extract progress constant and add goroutine comment in overview ([#831](https://github.com/rshade/finfocus/issues/831)) ([276b550](https://github.com/rshade/finfocus/commit/276b550e235b0bdd36765aa80dd20061e10725f0)), closes [#721](https://github.com/rshade/finfocus/issues/721)


### Documentation

* fix incorrect analyzers: in Pulumi.yaml claim in architecture doc ([#804](https://github.com/rshade/finfocus/issues/804)) ([7c75efc](https://github.com/rshade/finfocus/commit/7c75efcfd6b660cd41943e1535b3006f4ef04207)), closes [#758](https://github.com/rshade/finfocus/issues/758)
* **routing:** document routing limits in analyzer/policy-pack mode ([#771](https://github.com/rshade/finfocus/issues/771)) ([2cc58ce](https://github.com/rshade/finfocus/commit/2cc58ce59e8a3170c9fb1ad381bb2348c684fcd6)), closes [#759](https://github.com/rshade/finfocus/issues/759)
* v0.3.0 documentation audit fixes ([#711](https://github.com/rshade/finfocus/issues/711)) ([d4a71dc](https://github.com/rshade/finfocus/commit/d4a71dc5cfcd1041e7db1f9a842cb3e56f28f57d))

## [0.3.1](https://github.com/rshade/finfocus/compare/v0.3.0...v0.3.1) (2026-02-18)


### Added

* **logging:** add PhaseTimer and instrument overview command ([#712](https://github.com/rshade/finfocus/issues/712)) ([f721cb2](https://github.com/rshade/finfocus/commit/f721cb268f4488422b2fd87c84fc7f3c3014ed13))


### Fixed

* **cache:** append cache subdirectory to global fallback path ([#700](https://github.com/rshade/finfocus/issues/700)) ([6c3006f](https://github.com/rshade/finfocus/commit/6c3006fea9fdd50c4ae4db51e2b2364b7a45ae41)), closes [#680](https://github.com/rshade/finfocus/issues/680)


### Performance

* **tui:** launch TUI immediately with phase progress feedback ([#713](https://github.com/rshade/finfocus/issues/713)) ([2344de6](https://github.com/rshade/finfocus/commit/2344de6de32b6e7216e8bf918dffbed35d10a745))

## [0.3.0](https://github.com/rshade/finfocus/compare/v0.2.6...v0.3.0) (2026-02-17)


### Added

* **analyzer:** add cost threshold enforcement and structured cost ([#676](https://github.com/rshade/finfocus/issues/676)) ([474f525](https://github.com/rshade/finfocus/commit/474f525d9aa5e6dfc9bcb4578d4eac01abe5fe85))
* **cache:** replace JSON file cache with BoltDB backend ([#677](https://github.com/rshade/finfocus/issues/677)) ([618b718](https://github.com/rshade/finfocus/commit/618b7187b1de0cb5b237954b1401229f9ba479b2))
* **ci:** add benchmark PR reporting with benchstat comparison ([#675](https://github.com/rshade/finfocus/issues/675)) ([4615cba](https://github.com/rshade/finfocus/commit/4615cbaf1390e2ae889a7bb0701a785cbb8015e1))
* **cli:** add analyzer install and uninstall commands ([#633](https://github.com/rshade/finfocus/issues/633)) ([63d7e23](https://github.com/rshade/finfocus/commit/63d7e23fa332da950f98ae70b1b5e922ca156f6a))
* **cli:** add cost estimate command for what-if analysis ([#538](https://github.com/rshade/finfocus/issues/538)) ([bce24df](https://github.com/rshade/finfocus/commit/bce24df43166fd0cfb0aba671a0693db366b5d7b)), closes [#463](https://github.com/rshade/finfocus/issues/463)
* **cli:** add install script for one-command binary installation ([#668](https://github.com/rshade/finfocus/issues/668)) ([66c739a](https://github.com/rshade/finfocus/commit/66c739ac79c877eb5ef3d4c5d6ea7c9bb9fbf05e))
* **cli:** add recommendation dismissal and lifecycle management ([#557](https://github.com/rshade/finfocus/issues/557)) ([04e4f1a](https://github.com/rshade/finfocus/commit/04e4f1aa0981fcd6188e14309cd72c2a45a1d61c)), closes [#464](https://github.com/rshade/finfocus/issues/464)
* **cli:** add setup command for one-command bootstrap ([#650](https://github.com/rshade/finfocus/issues/650)) ([0b0e8e8](https://github.com/rshade/finfocus/commit/0b0e8e837727a301c949bbea2d47875717ead2a5))
* **cli:** add structured errors, semantic exit codes, and plugin lis… ([#647](https://github.com/rshade/finfocus/issues/647)) ([5c94e50](https://github.com/rshade/finfocus/commit/5c94e50492baece7aa91b04fa586c8465c391b8f))
* **cli:** add unified cost overview dashboard ([#509](https://github.com/rshade/finfocus/issues/509)) ([#584](https://github.com/rshade/finfocus/issues/584)) ([bccbc9d](https://github.com/rshade/finfocus/commit/bccbc9da8b5ecaa2c14b456e7b9c268b42386438))
* **cli:** automatic Pulumi project detection for cost commands ([#586](https://github.com/rshade/finfocus/issues/586)) ([2a6db87](https://github.com/rshade/finfocus/commit/2a6db873a1b8f58518a0b52bff12eb82030214f7))
* **cli:** wire router into commands for region-aware plugin selection ([#632](https://github.com/rshade/finfocus/issues/632)) ([e696591](https://github.com/rshade/finfocus/commit/e6965913a2605078ec68c9de6c97d8034166f5c2))
* **config:** split project-local and user-global .finfocus directories ([#651](https://github.com/rshade/finfocus/issues/651)) ([d29f7f9](https://github.com/rshade/finfocus/commit/d29f7f9002e591ec5408672262e5d4f824fa6f5a))
* **engine:** add tag-based filtering to BudgetFilterOptions ([#535](https://github.com/rshade/finfocus/issues/535)) ([085b689](https://github.com/rshade/finfocus/commit/085b689c7d95d602899f16d4cecc1211cf2a13f8)), closes [#532](https://github.com/rshade/finfocus/issues/532)
* **engine:** reliability and quality fixes  ([#661](https://github.com/rshade/finfocus/issues/661)) ([c3abedf](https://github.com/rshade/finfocus/commit/c3abedffdab676df4b5cec28a1a1d1f2c9d8b84e))
* **engine:** unified caching ([#660](https://github.com/rshade/finfocus/issues/660)) ([5ee1299](https://github.com/rshade/finfocus/commit/5ee12992de44d821339feee9625dae1990b16b6a))
* **registry:** add SHA256 checksum verification for plugin install ([#673](https://github.com/rshade/finfocus/issues/673)) ([b094a80](https://github.com/rshade/finfocus/commit/b094a802eb4da5a063f7d91ad77a5b2874078249))
* **router:** filter internal Pulumi resources from cost plugin routing ([#648](https://github.com/rshade/finfocus/issues/648)) ([879e8cb](https://github.com/rshade/finfocus/commit/879e8cbecffa93797e69d6a7584a06fde31f7805))
* **router:** support GCP zone normalization in normalizeToRegion ([#631](https://github.com/rshade/finfocus/issues/631)) ([3c5f69a](https://github.com/rshade/finfocus/commit/3c5f69a701a09428f97235623a902fb816a17433)), closes [#615](https://github.com/rshade/finfocus/issues/615)
* **tui:** display recommendations in resource detail view ([#585](https://github.com/rshade/finfocus/issues/585)) ([a57fcd9](https://github.com/rshade/finfocus/commit/a57fcd9eaa829fee2b66313c6502f90ac346ebe5))


### Fixed

* **ci:** grant write permissions to Claude workflow tokens ([#571](https://github.com/rshade/finfocus/issues/571)) ([427d1e4](https://github.com/rshade/finfocus/commit/427d1e4998cc5b3dc0856e942819f99466a4aba7))
* **deps:** update go dependencies ([#566](https://github.com/rshade/finfocus/issues/566)) ([e783168](https://github.com/rshade/finfocus/commit/e783168adad9e28da408d14fc456452d4b14835f))
* **deps:** update go dependencies ([#626](https://github.com/rshade/finfocus/issues/626)) ([500ced2](https://github.com/rshade/finfocus/commit/500ced2f34e079906f485ba8024bf01dac5c4b24))
* **deps:** update module github.com/charmbracelet/bubbles to v1 ([#627](https://github.com/rshade/finfocus/issues/627)) ([fc17976](https://github.com/rshade/finfocus/commit/fc179765791867ec997c3a3b2c76147c05a6ada2))
* **ingest:** pass cloud resource IDs and ARNs to plugins for actual cost lookup ([#574](https://github.com/rshade/finfocus/issues/574)) ([3bdc6ff](https://github.com/rshade/finfocus/commit/3bdc6ff3a24b0db0fb65142e6558c760df95230a)), closes [#380](https://github.com/rshade/finfocus/issues/380)
* **logging:** auto-create log directory before opening log file ([#618](https://github.com/rshade/finfocus/issues/618)) ([8b8717e](https://github.com/rshade/finfocus/commit/8b8717ea39968acd232fe04ecfc0fe24ece5d2ff)), closes [#591](https://github.com/rshade/finfocus/issues/591)
* **proto:** deep copy CostBreakdown to prevent source mutation ([#622](https://github.com/rshade/finfocus/issues/622)) ([ce45c21](https://github.com/rshade/finfocus/commit/ce45c2192dab54e94ca7c3ba245d702f7e6e7712)), closes [#614](https://github.com/rshade/finfocus/issues/614)
* **proto:** skip phantom $0 results from empty plugin responses ([#623](https://github.com/rshade/finfocus/issues/623)) ([862ead5](https://github.com/rshade/finfocus/commit/862ead53f40eb312319f47023a5ec87815594753)), closes [#593](https://github.com/rshade/finfocus/issues/593) [#595](https://github.com/rshade/finfocus/issues/595)
* **recorder:** remove ACTUAL_COSTS capability and add Supports() override ([#628](https://github.com/rshade/finfocus/issues/628)) ([d2a8b81](https://github.com/rshade/finfocus/commit/d2a8b818be2275bc4f4f956a0dd6ef1574733908)), closes [#594](https://github.com/rshade/finfocus/issues/594) [#596](https://github.com/rshade/finfocus/issues/596)
* **registry:** fall back to filesystem discovery for plugin removal ([#621](https://github.com/rshade/finfocus/issues/621)) ([156bbde](https://github.com/rshade/finfocus/commit/156bbdef7da1877e3b427369ff76fa3c2dd60f1b)), closes [#592](https://github.com/rshade/finfocus/issues/592)


### Changed

* **cli:** wrap bare error returns with descriptive context ([#634](https://github.com/rshade/finfocus/issues/634)) ([ec1c6a7](https://github.com/rshade/finfocus/commit/ec1c6a7e4023a7127a71be47df7de6efc15bcf32)), closes [#609](https://github.com/rshade/finfocus/issues/609)
* **core:** coderabbit follow-up cleanup from pulumi auto-detect PR ([#619](https://github.com/rshade/finfocus/issues/619)) ([ce1ec73](https://github.com/rshade/finfocus/commit/ce1ec73ddcfc4aaa2c829a2512e36b5bb176cc18))


### Chores

* release 0.3.0 ([#697](https://github.com/rshade/finfocus/issues/697)) ([360b061](https://github.com/rshade/finfocus/commit/360b06170fb44cc4383faf0888a65cef8e6ee41a))

## [0.2.6](https://github.com/rshade/finfocus/compare/v0.2.5...v0.2.6) (2026-02-02)


### Added

* **cli:** add flexible budget scoping (per-provider, per-type, per-tag) ([#509](https://github.com/rshade/finfocus/issues/509)) ([54b6680](https://github.com/rshade/finfocus/commit/54b6680506e087a3cd4809bd17be16e612ef7d94))
* **greenops:** add carbon emission equivalency calculations ([#515](https://github.com/rshade/finfocus/issues/515)) ([0b70143](https://github.com/rshade/finfocus/commit/0b70143e7e20b7f19a041bc09f671dcbc552f777))
* **router:** add intelligent multi-plugin routing for cost calculations ([#507](https://github.com/rshade/finfocus/issues/507)) ([3510f92](https://github.com/rshade/finfocus/commit/3510f92c10a5a27b6b0aa5e8ddb3b64fa587331c))


### Fixed

* **deps:** update module github.com/pulumi/pulumi/sdk/v3 to v3.218.0 ([#530](https://github.com/rshade/finfocus/issues/530)) ([dd653f8](https://github.com/rshade/finfocus/commit/dd653f8d4b436ae1b5b2c41007ece13e1e557547))


### Documentation

* updating readme and relevant documentation for new functions ([#524](https://github.com/rshade/finfocus/issues/524)) ([bda0f35](https://github.com/rshade/finfocus/commit/bda0f35a5d16b762658ba2ee777d5dfc064e0aa1))

## [0.2.5](https://github.com/rshade/finfocus/compare/v0.2.4...v0.2.5) (2026-01-30)


### Added

* **cli:** add budget threshold exit codes for CI/CD integration ([#496](https://github.com/rshade/finfocus/issues/496)) ([a5883ea](https://github.com/rshade/finfocus/commit/a5883ea6bf65673606e09aa045f6f06794fefdf1)), closes [#219](https://github.com/rshade/finfocus/issues/219)
* **cli:** add pagination and NDJSON streaming for CI/CD integration ([#488](https://github.com/rshade/finfocus/issues/488)) ([7026346](https://github.com/rshade/finfocus/commit/7026346cab6db708817b1450593113c9c9ebac8c)), closes [#122](https://github.com/rshade/finfocus/issues/122)
* **engine:** add budget health suite with status tracking, forecasting, and thresholds ([#494](https://github.com/rshade/finfocus/issues/494)) ([6c09cc4](https://github.com/rshade/finfocus/commit/6c09cc44ee2bfc5bb54f80e565f2b62da689f12a)), closes [#263](https://github.com/rshade/finfocus/issues/263) [#267](https://github.com/rshade/finfocus/issues/267)


### Fixed

* **deps:** update module github.com/pulumi/pulumi/sdk/v3 to v3.217.0 ([#500](https://github.com/rshade/finfocus/issues/500)) ([ee3bfca](https://github.com/rshade/finfocus/commit/ee3bfcaec88d28d9acce44a2e1c26ea9a0aab3e0))
* **deps:** update module github.com/rshade/finfocus-spec to v0.5.4 ([#477](https://github.com/rshade/finfocus/issues/477)) ([4b2424c](https://github.com/rshade/finfocus/commit/4b2424c02666c48e33105d3019fcbb115108d238))


### Changed

* add ConvertToProto and ConvertValueToString helpers for gRPC plugin communication ([#520](https://github.com/rshade/finfocus/issues/520)) ([5aaefc4](https://github.com/rshade/finfocus/commit/5aaefc42202846544b413a1fab6d62e8c16a7cd9))

## [0.2.4](https://github.com/rshade/finfocus/compare/v0.2.3...v0.2.4) (2026-01-21)


### Added

* **cli:** add budget status display with threshold alerts ([#466](https://github.com/rshade/finfocus/issues/466)) ([c7fee8b](https://github.com/rshade/finfocus/commit/c7fee8bd9951856e2d2ecd26b4d3cd1d9062a966))
* **cli:** complete plugin init with recorded fixtures ([#470](https://github.com/rshade/finfocus/issues/470)) ([dfa62fb](https://github.com/rshade/finfocus/commit/dfa62fb53acacfa15ee5c1defae076286f648a0e))


### Documentation

* **tui:** add budget, recommendations, and accessibility guides ([#472](https://github.com/rshade/finfocus/issues/472)) ([7d34d80](https://github.com/rshade/finfocus/commit/7d34d805e4d9f9c1b56c49d2313e1f823f6f3e27)), closes [#226](https://github.com/rshade/finfocus/issues/226) [#468](https://github.com/rshade/finfocus/issues/468) [#469](https://github.com/rshade/finfocus/issues/469)

## [0.2.3](https://github.com/rshade/finfocus/compare/v0.2.2...v0.2.3) (2026-01-19)


### Added

* **cli:** add version fallback for plugin install command ([#439](https://github.com/rshade/finfocus/issues/439)) ([29ae341](https://github.com/rshade/finfocus/commit/29ae341acfbe146117fa43644a403e6bd98eafaa)), closes [#430](https://github.com/rshade/finfocus/issues/430)
* **engine:** implement budget filtering and summary aggregation logic ([#446](https://github.com/rshade/finfocus/issues/446)) ([39ea80c](https://github.com/rshade/finfocus/commit/39ea80c5dee176986e97dee558c1a4e87fde9108))


### Fixed

* **registry:** make GitHub API tests platform-agnostic ([#453](https://github.com/rshade/finfocus/issues/453)) ([d8eac33](https://github.com/rshade/finfocus/commit/d8eac33ba963b002f72923dc9b31574d27eaf723)), closes [#452](https://github.com/rshade/finfocus/issues/452)


### Documentation

* **cli:** document --estimate-confidence flag for cost actual command ([a2684ae](https://github.com/rshade/finfocus/commit/a2684ae6fe931e273e9cbb8041349ef3b280bd14)), closes [#333](https://github.com/rshade/finfocus/issues/333)
* **core:** update documentation for E2E testing and plugin ecosystem ([#454](https://github.com/rshade/finfocus/issues/454)) ([ee8d893](https://github.com/rshade/finfocus/commit/ee8d89328a5c169a6305f1e7afe6eeca49ac2b13))
* **deployment:** expand deployment, security, config, troubleshooting, and support guides ([#441](https://github.com/rshade/finfocus/issues/441)) ([6edb8ef](https://github.com/rshade/finfocus/commit/6edb8efc4e6cb73dfe67ec6332231af8286ff1fe)), closes [#349](https://github.com/rshade/finfocus/issues/349) [#350](https://github.com/rshade/finfocus/issues/350) [#351](https://github.com/rshade/finfocus/issues/351) [#352](https://github.com/rshade/finfocus/issues/352) [#353](https://github.com/rshade/finfocus/issues/353)

## [0.2.2](https://github.com/rshade/finfocus/compare/v0.2.1...v0.2.2) (2026-01-18)


### Added

* **cli:** implement v0.2.1 developer experience improvements ([#426](https://github.com/rshade/finfocus/issues/426)) ([6de19ee](https://github.com/rshade/finfocus/commit/6de19ee1b938300c56eb58a5d7826ac3d970f13a)), closes [#115](https://github.com/rshade/finfocus/issues/115)


### Fixed

* **registry:** resolve Windows test failures and add plugin robustness improvements ([#436](https://github.com/rshade/finfocus/issues/436)) ([3338686](https://github.com/rshade/finfocus/commit/3338686c43ed469d273f7a1e1dc95478385b68b2))

## [0.2.1](https://github.com/rshade/finfocus/compare/v0.2.0...v0.2.1) (2026-01-17)


### Fixed

* **cli:** resolve plugin mode detection and date validation issues ([#418](https://github.com/rshade/finfocus/issues/418)) ([f3da648](https://github.com/rshade/finfocus/commit/f3da64825ae4dddc881ab2fba817f35da8716e46)), closes [#114](https://github.com/rshade/finfocus/issues/114)
* **test:** align JSON output tests with finfocus wrapper pattern ([#425](https://github.com/rshade/finfocus/issues/425)) ([9ac9dc2](https://github.com/rshade/finfocus/commit/9ac9dc2b03625e349ffd0405b93c1115530ff870)), closes [#424](https://github.com/rshade/finfocus/issues/424) [#417](https://github.com/rshade/finfocus/issues/417) [#414](https://github.com/rshade/finfocus/issues/414)

## [0.2.0](https://github.com/rshade/finfocus/compare/v0.1.4...v0.2.0) (2026-01-15)


### Added

* **plugin:** implement info and dry-run discovery ([#398](https://github.com/rshade/finfocus/issues/398)) ([a768d4a](https://github.com/rshade/finfocus/commit/a768d4aa0ac26aa4b10918aedfe2670cd29f1afc)), closes [#401](https://github.com/rshade/finfocus/issues/401)


### Chores

* release 0.2.0 ([#416](https://github.com/rshade/finfocus/issues/416)) ([d151885](https://github.com/rshade/finfocus/commit/d1518857008257c1f32af6766ba467896f1ddaa2))

## [0.1.4](https://github.com/rshade/finfocus/compare/v0.1.3...v0.1.4) (2026-01-10)


### Added

* **cli:** add cost recommendations command with action type filtering ([#375](https://github.com/rshade/finfocus/issues/375)) ([1d32dca](https://github.com/rshade/finfocus/commit/1d32dca6b19b5191a341d740093e26520f36328a)), closes [#298](https://github.com/rshade/finfocus/issues/298)
* **cli:** add Pulumi tool plugin mode support ([#379](https://github.com/rshade/finfocus/issues/379)) ([62bf5c7](https://github.com/rshade/finfocus/commit/62bf5c7b5ec02f4bbd2d0c4bbec97af56655e26e)), closes [#246](https://github.com/rshade/finfocus/issues/246)
* **cli:** add state-based actual cost estimation with confidence levels ([#382](https://github.com/rshade/finfocus/issues/382)) ([80f8c28](https://github.com/rshade/finfocus/commit/80f8c28164da9671cb62cf7b1efb6c2e96626211)), closes [#380](https://github.com/rshade/finfocus/issues/380)
* **cli:** enhance cost recommendations with TUI and summary mode ([#377](https://github.com/rshade/finfocus/issues/377)) ([4c900cb](https://github.com/rshade/finfocus/commit/4c900cb1e1835ad89bd25e34c404fd7bfbe61dc8)), closes [#216](https://github.com/rshade/finfocus/issues/216)
* **proto:** add pre-flight request validation using pluginsdk ([#372](https://github.com/rshade/finfocus/issues/372)) ([e53f2d6](https://github.com/rshade/finfocus/commit/e53f2d6a09496603ae2f5bac9d623c1537419083)), closes [#233](https://github.com/rshade/finfocus/issues/233)
* **registry:** auto-select latest plugin version ([#391](https://github.com/rshade/finfocus/issues/391)) ([48c4fa3](https://github.com/rshade/finfocus/commit/48c4fa36722eaaf16750ecc3c08c364fce199390))
* **tui:** add interactive cost display with Bubble Tea ([#345](https://github.com/rshade/finfocus/issues/345)) ([de8645c](https://github.com/rshade/finfocus/commit/de8645c543dc354a881f8df3b52a6ae14198cf33)), closes [#106](https://github.com/rshade/finfocus/issues/106)


### Fixed

* **deps:** update go dependencies ([#355](https://github.com/rshade/finfocus/issues/355)) ([f2694d8](https://github.com/rshade/finfocus/commit/f2694d8eef7d4f4bce5db0bc6360c7ae0d0739c8))
* **deps:** update go dependencies ([#388](https://github.com/rshade/finfocus/issues/388)) ([d893f98](https://github.com/rshade/finfocus/commit/d893f98075f88e918bcabb56c85fc9cfd74c513f))


### Documentation

* fixing markdownlint issues ([#381](https://github.com/rshade/finfocus/issues/381)) ([11e21bc](https://github.com/rshade/finfocus/commit/11e21bcb8de8062cd6bf1de08f178fbbe030d717))
* update roadmap and README for completed milestones ([#373](https://github.com/rshade/finfocus/issues/373)) ([2c8f16b](https://github.com/rshade/finfocus/commit/2c8f16b9ff48e81b776040966adb1087bc7592dc)), closes [#320](https://github.com/rshade/finfocus/issues/320)
* updating roadmap and fixing links ([#363](https://github.com/rshade/finfocus/issues/363)) ([98da1c2](https://github.com/rshade/finfocus/commit/98da1c2a3675e89e58ecbc6c27b5ca441288c908))
* updating roadmap and fixing links ([#363](https://github.com/rshade/finfocus/issues/363)) ([8e5395b](https://github.com/rshade/finfocus/commit/8e5395b75033a7c3518f577b995fb77fd57373e4))

## [0.1.3](https://github.com/rshade/finfocus/compare/v0.1.2...v0.1.3) (2025-12-27)


### Added

* add integration tests for --filter flag across cost commands ([#300](https://github.com/rshade/finfocus/issues/300)) ([efcebf6](https://github.com/rshade/finfocus/commit/efcebf60efb48f1f57704a24b738478fa8393518)), closes [#249](https://github.com/rshade/finfocus/issues/249)
* **analyzer:** add ResourceID passthrough for recommendation correlation ([#347](https://github.com/rshade/finfocus/issues/347)) ([680b80a](https://github.com/rshade/finfocus/commit/680b80af73acc657dac79d6bf012a7bf0b3af35b)), closes [#106](https://github.com/rshade/finfocus/issues/106)
* **analyzer:** implement Pulumi Analyzer plugin for zero-click cost estimation ([#229](https://github.com/rshade/finfocus/issues/229)) ([2070b05](https://github.com/rshade/finfocus/commit/2070b05513f6e9ae2580930c02abed8fec3fe790))
* **ci:** add automated nightly failure analysis workflow ([#297](https://github.com/rshade/finfocus/issues/297)) ([ab7c516](https://github.com/rshade/finfocus/commit/ab7c516a8b269f578ba309c68d1dd291ef2d00ef)), closes [#271](https://github.com/rshade/finfocus/issues/271)
* **conformance:** add plugin conformance testing framework ([#215](https://github.com/rshade/finfocus/issues/215)) ([c37cc22](https://github.com/rshade/finfocus/commit/c37cc2283919b4ba4ff736f15f42db7c18297fc5)), closes [#201](https://github.com/rshade/finfocus/issues/201)
* **e2e:** implement E2E testing framework with Pulumi Automation API ([#238](https://github.com/rshade/finfocus/issues/238)) ([ee23ff2](https://github.com/rshade/finfocus/commit/ee23ff2b19b348086e83969457c6927a787b96ac)), closes [#177](https://github.com/rshade/finfocus/issues/177)
* implement CLI filter flag with validation and integration tests ([#332](https://github.com/rshade/finfocus/issues/332)) ([b358566](https://github.com/rshade/finfocus/commit/b3585665e7192b74d6bebfaf3fe5be13c8e8d5e6))
* implement sustainability metrics and finalize plugin sdk mapping ([#315](https://github.com/rshade/finfocus/issues/315)) ([f207c53](https://github.com/rshade/finfocus/commit/f207c534fcdd4c64b5498a459529da6a19eec1fa))
* **plugin:** add reference recorder plugin for request capture and mock responses ([#293](https://github.com/rshade/finfocus/issues/293)) ([733c2f9](https://github.com/rshade/finfocus/commit/733c2f969952718ecde99ea9a8b5a64c74b6ac58))
* **tui:** add shared TUI package with Bubble Tea/Lip Gloss components ([#258](https://github.com/rshade/finfocus/issues/258)) ([e049460](https://github.com/rshade/finfocus/commit/e049460e4ccd5545f456ecf9d2051a6f0bac94f9))
* **tui:** add Spinner and Table components from bubbles library ([#341](https://github.com/rshade/finfocus/issues/341)) ([992db5a](https://github.com/rshade/finfocus/commit/992db5ab4ef20cdce6e1f5d6c1def7382ff03628))


### Fixed

* **deps:** update go dependencies ([#281](https://github.com/rshade/finfocus/issues/281)) ([73364d6](https://github.com/rshade/finfocus/commit/73364d66cf1d53512867cf203689998dcc9b3af6))
* **deps:** update go dependencies ([#314](https://github.com/rshade/finfocus/issues/314)) ([c09f298](https://github.com/rshade/finfocus/commit/c09f298281c8b7e18d47fe086dd6fb5d921fd571))
* **deps:** update module github.com/rshade/finfocus-spec to v0.4.3 ([#211](https://github.com/rshade/finfocus/issues/211)) ([4cb56d9](https://github.com/rshade/finfocus/commit/4cb56d928ab0b5887fd2fc56c182383d9eedfffe))
* **deps:** update module github.com/spf13/cobra to v1.10.2 ([#240](https://github.com/rshade/finfocus/issues/240)) ([ad3bfd7](https://github.com/rshade/finfocus/commit/ad3bfd7b92d189a912dbae3ae10bbda2067e6bf2))
* update Go version to 1.25.6 and improve plugin integration tests ([#244](https://github.com/rshade/finfocus/issues/244)) ([4f383df](https://github.com/rshade/finfocus/commit/4f383df0df1e1d4d3d23259adef8eb29d6ea41e9))


### Changed

* **pluginhost:** remove PORT env var, use --port flag only ([#295](https://github.com/rshade/finfocus/issues/295)) ([46bcdf2](https://github.com/rshade/finfocus/commit/46bcdf24b718e6f43f0d8f5cf3092d79ac35f8ec))
* **pluginsdk:** adopt pluginsdk environment variable constants ([#272](https://github.com/rshade/finfocus/issues/272)) ([8c6e616](https://github.com/rshade/finfocus/commit/8c6e616bcc33bcd79a599d9a31b218e4aa67c34c)), closes [#230](https://github.com/rshade/finfocus/issues/230)


### Documentation

* **all:** synchronize documentation with codebase features ([#257](https://github.com/rshade/finfocus/issues/257)) ([5881cdc](https://github.com/rshade/finfocus/commit/5881cdcbbd27705d35de3de285411ebcabe4b602)), closes [#256](https://github.com/rshade/finfocus/issues/256)

## [0.1.2](https://github.com/rshade/finfocus/compare/v0.1.1...v0.1.2) (2025-12-03)


### Added

* **logging:** integrate zerolog logging across all components ([#206](https://github.com/rshade/finfocus/issues/206)) ([c152d05](https://github.com/rshade/finfocus/commit/c152d0537c394ffd4a0f07554ec12116cb5dc4a2))


### Fixed

* comprehensive input validation and error handling improvements ([#196](https://github.com/rshade/finfocus/issues/196)) ([47b0e36](https://github.com/rshade/finfocus/commit/47b0e369db86f6268a5e9d0aba87ae5f77773379))
* **deps:** update module github.com/masterminds/semver/v3 to v3.4.0 ([#199](https://github.com/rshade/finfocus/issues/199)) ([be86a7e](https://github.com/rshade/finfocus/commit/be86a7ef047d938b4a2c87ad7fff8f727be693ee))
* **pluginhost:** prevent race condition in plugin port allocation ([#192](https://github.com/rshade/finfocus/issues/192)) ([42c4a0a](https://github.com/rshade/finfocus/commit/42c4a0a488a0aa3f528579640e49ba77c3198d71))

## [0.1.1](https://github.com/rshade/finfocus/compare/v0.1.0...v0.1.1) (2025-11-29)


### Added

* **pluginsdk:** add UnaryInterceptors support to ServeConfig ([#191](https://github.com/rshade/finfocus/issues/191)) ([e05757a](https://github.com/rshade/finfocus/commit/e05757ad914d0299387cb6a1377ad5d99c843653))


### Changed

* **core:** use pluginsdk from finfocus-spec ([#189](https://github.com/rshade/finfocus/issues/189)) ([23ae52e](https://github.com/rshade/finfocus/commit/23ae52e4669ba900f6e829d45c63dfb3000cdee7))

## [0.1.0](https://github.com/rshade/finfocus/compare/v0.0.1...v0.1.0) (2025-11-26)


### ⚠ BREAKING CHANGES

* remove encryption from config, use environment variables for secrets ([#149](https://github.com/rshade/finfocus/issues/149))

### Added

* adding in testing ([#155](https://github.com/rshade/finfocus/issues/155)) ([4680d9c](https://github.com/rshade/finfocus/commit/4680d9c9aab57cd8df749dd6f1518805533420a6))
* **cli:** implement plugin install/update/remove commands ([#171](https://github.com/rshade/finfocus/issues/171)) ([c93f761](https://github.com/rshade/finfocus/commit/c93f761e5181830f5b58a6790e7241358999b43e))
* complete actual cost pipeline with cross-provider aggregation t… ([#52](https://github.com/rshade/finfocus/issues/52)) ([c0b032f](https://github.com/rshade/finfocus/commit/c0b032f78531a267b4db155c2f38c35f46c4c3b2))
* complete CLI skeleton implementation with missing flags and tests ([#15](https://github.com/rshade/finfocus/issues/15)) ([994a859](https://github.com/rshade/finfocus/commit/994a859283c1736ee204c3cce745f421ef405927)), closes [#3](https://github.com/rshade/finfocus/issues/3)
* complete plugin development SDK and template system ([#54](https://github.com/rshade/finfocus/issues/54)) ([bee3dec](https://github.com/rshade/finfocus/commit/bee3dec866b9b7f37f686cfa2da10e2bbfa2699b))
* **engine,cli:** implement comprehensive error aggregation system ([#174](https://github.com/rshade/finfocus/issues/174)) ([cc31cb5](https://github.com/rshade/finfocus/commit/cc31cb54fd07d71d6df2117114a07bba200ab962))
* **engine:** implement projected cost pipeline with enhanced spec fa… ([#31](https://github.com/rshade/finfocus/issues/31)) ([2408b47](https://github.com/rshade/finfocus/commit/2408b472154b7b9d92ee09dcbe0fe128557da1a9))
* implement comprehensive actual cost pipeline with aggregation and filtering ([#36](https://github.com/rshade/finfocus/issues/36)) ([db18307](https://github.com/rshade/finfocus/commit/db18307c1ed992ee6a09417341b78bfd43b6e333))
* implement comprehensive CI/CD pipeline setup ([#20](https://github.com/rshade/finfocus/issues/20)) ([71d4a70](https://github.com/rshade/finfocus/commit/71d4a70a083a043529f8ee01ace28284e7a48d0b)), closes [#11](https://github.com/rshade/finfocus/issues/11)
* implement comprehensive configuration management system ([#37](https://github.com/rshade/finfocus/issues/37)) ([4a21a0c](https://github.com/rshade/finfocus/commit/4a21a0cf1a9c815768e90eebb831d61107554fa0))
* implement comprehensive configuration management system ([#38](https://github.com/rshade/finfocus/issues/38)) ([a06d03b](https://github.com/rshade/finfocus/commit/a06d03b4ad0f122a9d9e4967e9562add0a59c03f))
* implement comprehensive logging and error handling infrastructure ([#59](https://github.com/rshade/finfocus/issues/59)) ([615daaf](https://github.com/rshade/finfocus/commit/615daaf7bf3f1ec45b7b83603c2a70cc3d7f7ac1)), closes [#10](https://github.com/rshade/finfocus/issues/10)
* implement comprehensive testing framework and strategy ([#58](https://github.com/rshade/finfocus/issues/58)) ([c8451af](https://github.com/rshade/finfocus/commit/c8451af5f8a57b901aa15bf2287d8cf6e695a4f4))
* integrate real proto definitions from finfocus-spec ([247fd5b](https://github.com/rshade/finfocus/commit/247fd5b96e850669e4277519b367048dcb23d3e2))
* **logging:** implement zerolog distributed tracing with debug mode ([#184](https://github.com/rshade/finfocus/issues/184)) ([4be8b26](https://github.com/rshade/finfocus/commit/4be8b26290e2b9eb182082770f78f7db7f31adb9))
* **pluginsdk:** implement Supports() gRPC handler ([#165](https://github.com/rshade/finfocus/issues/165)) ([2034a52](https://github.com/rshade/finfocus/commit/2034a52f6cd8d160bfdfcbe0d94b4a9cca5020ba))


### Fixed

* add index.md for GitHub Pages landing page and fix workflow validation ([#96](https://github.com/rshade/finfocus/issues/96)) ([609e4e2](https://github.com/rshade/finfocus/commit/609e4e2df7c7b51639b21abd2f5f10081658773c))
* add proper CSS styling and layout improvements for GitHub Pages ([#107](https://github.com/rshade/finfocus/issues/107)) ([242b3d0](https://github.com/rshade/finfocus/commit/242b3d06d0138c86a827b2dc8a3edc687b5d72bb))
* add proper CSS styling and layout improvements for GitHub Pages ([#143](https://github.com/rshade/finfocus/issues/143)) ([de35bac](https://github.com/rshade/finfocus/commit/de35bacf1537c5029e8dfd0a18ca2fa6e79a887f))
* **deps:** update github.com/rshade/finfocus-spec digest to 1130a00 ([#39](https://github.com/rshade/finfocus/issues/39)) ([16112bc](https://github.com/rshade/finfocus/commit/16112bca7bb78716bd1ac4da9c323fabf10c9774))
* **deps:** update github.com/rshade/finfocus-spec digest to 241cb09 ([#32](https://github.com/rshade/finfocus/issues/32)) ([39a83d8](https://github.com/rshade/finfocus/commit/39a83d8b877be68e2cccacd51e7cc564a8abe69f))
* **deps:** update github.com/rshade/finfocus-spec digest to 35b5694 ([#79](https://github.com/rshade/finfocus/issues/79)) ([8d03c3e](https://github.com/rshade/finfocus/commit/8d03c3e2b4d7ffe26428ce1ee5012d3e2c508cb9))
* **deps:** update github.com/rshade/finfocus-spec digest to 5825eaa ([#60](https://github.com/rshade/finfocus/issues/60)) ([3bdc514](https://github.com/rshade/finfocus/commit/3bdc5144141bb05430979fd69614bbcde998cde4))
* **deps:** update github.com/rshade/finfocus-spec digest to 79d1a15 ([#53](https://github.com/rshade/finfocus/issues/53)) ([e9f4add](https://github.com/rshade/finfocus/commit/e9f4add667a4ef4ca26abb724fbfb5dc831530bc))
* **deps:** update github.com/rshade/finfocus-spec digest to a085bd2 ([#25](https://github.com/rshade/finfocus/issues/25)) ([bbf4974](https://github.com/rshade/finfocus/commit/bbf4974e6a18dc956c8e8b25a9ed95cc3203bea2))
* **deps:** update github.com/rshade/finfocus-spec digest to d9f31a6 ([#16](https://github.com/rshade/finfocus/issues/16)) ([644ba4e](https://github.com/rshade/finfocus/commit/644ba4ec5dec924a386a0a0e8613335860ed4e80))
* **deps:** update github.com/rshade/finfocus-spec digest to e3ffb28 ([#67](https://github.com/rshade/finfocus/issues/67)) ([0135b43](https://github.com/rshade/finfocus/commit/0135b4395c4e8fa98e2ed69d3c48ecb8080805a6))
* **deps:** update go dependencies ([#159](https://github.com/rshade/finfocus/issues/159)) ([b2ad29f](https://github.com/rshade/finfocus/commit/b2ad29fff1ef33a2428a851b02e043f235ea0dad))
* **deps:** update go dependencies ([#33](https://github.com/rshade/finfocus/issues/33)) ([e54dcb3](https://github.com/rshade/finfocus/commit/e54dcb39d08beeb16cbd484d547abd88037c7443))
* **deps:** update go dependencies ([#40](https://github.com/rshade/finfocus/issues/40)) ([e59e319](https://github.com/rshade/finfocus/commit/e59e319cb6b620daecbd786174b98c5004613dc3))
* **deps:** update go dependencies ([#49](https://github.com/rshade/finfocus/issues/49)) ([8b99267](https://github.com/rshade/finfocus/commit/8b99267eb48d6a6f0cbf79d6d84e82b34b1025ff))
* **deps:** update module github.com/rshade/finfocus-spec to v0.2.0 ([#167](https://github.com/rshade/finfocus/issues/167)) ([b6c9271](https://github.com/rshade/finfocus/commit/b6c92712fc62c90a476e937d4c1dc90882229eaf))
* **deps:** update module github.com/spf13/cobra to v1.9.1 ([#17](https://github.com/rshade/finfocus/issues/17)) ([2e0e8aa](https://github.com/rshade/finfocus/commit/2e0e8aaf7633dfb32e44ab999845bce595be7827))
* **deps:** update module google.golang.org/protobuf to v1.36.10 ([#61](https://github.com/rshade/finfocus/issues/61)) ([5dd8cae](https://github.com/rshade/finfocus/commit/5dd8cae604c72d646afe2adc61d3589b3ace763e))


### Changed

* remove encryption from config, use environment variables for secrets ([#149](https://github.com/rshade/finfocus/issues/149)) ([2e3a07b](https://github.com/rshade/finfocus/commit/2e3a07b6d122ef37e0cff9b9a3d025855b92881b)), closes [#99](https://github.com/rshade/finfocus/issues/99)


### Documentation

* complete Vantage plugin documentation ([#145](https://github.com/rshade/finfocus/issues/145)) ([06e6cd7](https://github.com/rshade/finfocus/commit/06e6cd70a9328bde6d6d736146fe16b088aa1f6d)), closes [#103](https://github.com/rshade/finfocus/issues/103)
* first pass at github pages ([#88](https://github.com/rshade/finfocus/issues/88)) ([ceee2f3](https://github.com/rshade/finfocus/commit/ceee2f3fb632f0d1c8960bb36fce1e111988efd3))
* ratify constitution v1.0.0 (establish governance principles) ([#152](https://github.com/rshade/finfocus/issues/152)) ([d40ac0f](https://github.com/rshade/finfocus/commit/d40ac0fab2707b1acf7a0e2ba0db87e424f4afbe))
* update constitution for docstrings ([#176](https://github.com/rshade/finfocus/issues/176)) ([5053db5](https://github.com/rshade/finfocus/commit/5053db5865b6ecf6e2ec430181a7c9445b47cdab))

## [Unreleased]

### BREAKING CHANGES

- **Removed encryption functionality from config package**: The built-in encryption system using PBKDF2 has been completely removed due to security concerns about weak key derivation. Users should now store sensitive values (API keys, credentials) as environment variables instead of in configuration files. This is the industry-standard approach for CLI tools and follows best practices for secret management.
  - Removed `EncryptValue()` and `DecryptValue()` methods from Config
  - Removed `--encrypt` flag from `finfocus config set` command
  - Removed `--decrypt` flag from `finfocus config get` command
  - Removed all encryption-related infrastructure (deriveKey, master key management)

  **Migration Guide**:
  - Remove any encrypted values from your `~/.finfocus/config.yaml`
  - Store sensitive values as environment variables using the pattern: `FINFOCUS_PLUGIN_<PLUGIN_NAME>_<KEY_NAME>`
  - Example: `export FINFOCUS_PLUGIN_AWS_SECRET_KEY="your-secret"`
  - Environment variables automatically override config file values

### Changed

- Updated CLI command documentation to recommend environment variables for sensitive data
- Updated README with comprehensive configuration and environment variable documentation
- Simplified config package by removing unused encryption dependencies

### Removed

- PBKDF2-based encryption key derivation (security vulnerability)
- AES-256-GCM encryption for configuration values
- Master key file creation and management
- Encryption-related tests and validation

## [0.1.0] - 2025-01-14

### Added

- Initial release of FinFocus Core CLI
- Projected cost calculation from Pulumi plans
- Actual cost queries with time ranges and filtering
- Cross-provider cost aggregation
- Plugin-based architecture for extensibility
- Configuration management system
- Multiple output formats (table, JSON, NDJSON)
- Resource grouping and filtering capabilities
- Comprehensive testing framework
