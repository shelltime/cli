# Changelog

## [0.1.106](https://github.com/shelltime/cli/compare/v0.1.105...v0.1.106) (2026-12-24)


### Features

* **auth:** name the permission a token lacks and drop refused data ([#405](https://github.com/shelltime/cli/issues/405)) ([0eca402](https://github.com/shelltime/cli/commit/0eca402e83e7baca00aa6dd01b476f7267aa5d73))

## [0.1.105](https://github.com/shelltime/cli/compare/v0.1.104...v0.1.105) (2026-12-23)


### Features

* **commands:** end shelltime init on what works and one next step ([#400](https://github.com/shelltime/cli/issues/400)) ([a8cba77](https://github.com/shelltime/cli/commit/a8cba770a457be4bda1f1b58882a12724f137931))
* **commands:** sign in with a QR code (shelltime auth --qrcode) ([#401](https://github.com/shelltime/cli/issues/401)) ([f0843ea](https://github.com/shelltime/cli/commit/f0843eae1d27ab95006613834620dd95ac7248e6))


### Bug Fixes

* **model:** load Grok Build TUI login for quota sync ([#402](https://github.com/shelltime/cli/issues/402)) ([7cfcea9](https://github.com/shelltime/cli/commit/7cfcea96ab7c796d6e0d9c7a9b233c3359a6a966))


### Code Refactoring

* **commands:** shorten what the commands print ([#404](https://github.com/shelltime/cli/issues/404)) ([10e2d9e](https://github.com/shelltime/cli/commit/10e2d9e137ddda6411fcb100e9cb5abeedb56966))

## [0.1.104](https://github.com/shelltime/cli/compare/v0.1.103...v0.1.104) (2026-12-22)


### Features

* **grok:** add Grok Build OTEL/hooks telemetry, usage monitor, and migrate Cursor ([#392](https://github.com/shelltime/cli/issues/392)) ([c791856](https://github.com/shelltime/cli/commit/c79185646f3dbd4c0727de6934ecc41a6c87245d))
* **model:** mask API keys, passwords and connection strings before upload ([#399](https://github.com/shelltime/cli/issues/399)) ([031e65c](https://github.com/shelltime/cli/commit/031e65c3e491ac2e30afa111b7b7aa1dd14ff67b))


### Documentation

* clean and streamline README and CLAUDE.md ([#390](https://github.com/shelltime/cli/issues/390)) ([081c942](https://github.com/shelltime/cli/commit/081c942f8fb77e4e1edd91e75767a558f40ae13c))
* correct data masking claims and cover Grok Build in CLAUDE.md ([#398](https://github.com/shelltime/cli/issues/398)) ([55ff62c](https://github.com/shelltime/cli/commit/55ff62cf3db25be1fb8faae1ae547972fdf83bd0))

## [0.1.103](https://github.com/shelltime/cli/compare/v0.1.102...v0.1.103) (2026-12-17)


### Features

* **codex:** follow codex-rs/otel for guardian reviews, SSE deltas and cache writes ([#384](https://github.com/shelltime/cli/issues/384)) ([e9301d1](https://github.com/shelltime/cli/commit/e9301d102d600c266173da8355b3e1481e3615df))
* **daemon:** upload pending commands after a flush interval ([#382](https://github.com/shelltime/cli/issues/382)) ([ae73c84](https://github.com/shelltime/cli/commit/ae73c84ebf16683f33b959a7a8fc21229c2b5fa0))
* **release:** adopt GoReleaser v2.20 features and add a release check with an HTML report ([#385](https://github.com/shelltime/cli/issues/385)) ([252cdcc](https://github.com/shelltime/cli/commit/252cdcc2129a404ada05e7a4b10f220849d32622))


### Bug Fixes

* **cli:** report failures and finish init without the daemon ([#380](https://github.com/shelltime/cli/issues/380)) ([88d8382](https://github.com/shelltime/cli/commit/88d83822a8021c73ac23a9c0accb23b252e99356))
* **model:** hide --value of vault commands named through an alias ([#378](https://github.com/shelltime/cli/issues/378)) ([fbd407a](https://github.com/shelltime/cli/commit/fbd407afca9d8db6fd61491ef57fd2419f7fc44a))
* **stloader:** print plain lines instead of spinner frames off a terminal ([#381](https://github.com/shelltime/cli/issues/381)) ([b57194d](https://github.com/shelltime/cli/commit/b57194da35c9c6c98b475c76ab1732c5408264cc))


### Performance Improvements

* **commands:** draw tables in-repo instead of with tablewriter ([#387](https://github.com/shelltime/cli/issues/387)) ([772b88c](https://github.com/shelltime/cli/commit/772b88ca25f14c780e22bfdecbb8e52b8516940f))
* **hooks:** send zsh track events to the daemon without starting the CLI ([#377](https://github.com/shelltime/cli/issues/377)) ([0245e79](https://github.com/shelltime/cli/commit/0245e79dd792b7b41869ad0388239c643032ed9f))
* **hooks:** track bash and fish commands in the background after they end ([#383](https://github.com/shelltime/cli/issues/383)) ([25469f1](https://github.com/shelltime/cli/commit/25469f1421be608a333041da2a45ac75b481cfc5))


### Code Refactoring

* **cli:** move to urfave/cli v3 ([#389](https://github.com/shelltime/cli/issues/389)) ([a895d72](https://github.com/shelltime/cli/commit/a895d72d26f5103ee11da4710400bd51720de1f6))
* Go 1.27 modernizers, drop go-git, clear staticcheck findings ([#388](https://github.com/shelltime/cli/issues/388)) ([8351e3f](https://github.com/shelltime/cli/commit/8351e3ff0d27fe73222caea74e595b10fdc06024))


### Miscellaneous Chores

* **deps:** upgrade Go modules to latest and Go to 1.27.5 ([#386](https://github.com/shelltime/cli/issues/386)) ([b4f6dd9](https://github.com/shelltime/cli/commit/b4f6dd9b01559c526e3c4ccbf67d466cacd54dd2))

## [0.1.102](https://github.com/shelltime/cli/compare/v0.1.101...v0.1.102) (2026-12-13)


### Features

* **vault:** podman-sync registers vault items as podman secrets ([#374](https://github.com/shelltime/cli/issues/374)) ([296bf3b](https://github.com/shelltime/cli/commit/296bf3becfb9684f9a032130ef169114ab1ffd02))


### Bug Fixes

* **agenthook:** record an Antigravity remote conversation's commands as one session ([#376](https://github.com/shelltime/cli/issues/376)) ([696d58f](https://github.com/shelltime/cli/commit/696d58f37fc8f573df692e8934ba1dbc22adf194))

## [0.1.101](https://github.com/shelltime/cli/compare/v0.1.100...v0.1.101) (2026-12-10)


### Features

* **cli:** install Cursor and Antigravity hooks globally with --global ([#367](https://github.com/shelltime/cli/issues/367)) ([f0ce50e](https://github.com/shelltime/cli/commit/f0ce50e26669371314c5c06c11fb6fd317195cd6))
* **daemon:** read Antigravity quota with `agy usage --json` ([#369](https://github.com/shelltime/cli/issues/369)) ([3b512d5](https://github.com/shelltime/cli/commit/3b512d5d65dabd4beb81b8b42fa72786158d84ba))
* **vault:** run, export, rm, history, restore and deleted; any binary file ([#373](https://github.com/shelltime/cli/issues/373)) ([9e2815d](https://github.com/shelltime/cli/commit/9e2815d2ad1d92fbcd7300693ce52084ddcd7961))
* **vault:** shelltime vault ls/set/get/logs, with files ([#372](https://github.com/shelltime/cli/issues/372)) ([98adc4f](https://github.com/shelltime/cli/commit/98adc4f97dc56615d156b116642a0fc60ab2f327))


### Continuous Integration

* move to free GitHub-hosted runners ([#371](https://github.com/shelltime/cli/issues/371)) ([1b28799](https://github.com/shelltime/cli/commit/1b287999dc7e82fa5c0ff8e6acecc8d6deb2e528))

## [0.1.100](https://github.com/shelltime/cli/compare/v0.1.99...v0.1.100) (2026-11-29)


### Features

* **agenthook:** capture token usage from Cursor and Antigravity hooks ([#363](https://github.com/shelltime/cli/issues/363)) ([57b781d](https://github.com/shelltime/cli/commit/57b781d58dc9554b237bc23799bbd05419e0c571))
* **agenthook:** record Antigravity remote agent commands from the login shell ([#366](https://github.com/shelltime/cli/issues/366)) ([661c85f](https://github.com/shelltime/cli/commit/661c85f2edda65c1999b986a744788019601e11b))
* **aicode:** add Cursor and Antigravity usage backfill and daemon sync ([#364](https://github.com/shelltime/cli/issues/364)) ([3521be0](https://github.com/shelltime/cli/commit/3521be01a8a75df328bf96d02b3fcb245f63ed05))


### Bug Fixes

* **agenthook:** link Cursor and Antigravity pull requests for PR comments ([#365](https://github.com/shelltime/cli/issues/365)) ([8685792](https://github.com/shelltime/cli/commit/8685792a3e6136d64e8719ee73408591e2b56cec))


### Miscellaneous Chores

* **agents:** install shelltime hooks for agy and cursor ([#361](https://github.com/shelltime/cli/issues/361)) ([48a978b](https://github.com/shelltime/cli/commit/48a978b61155c374828484388d4961ce246c8603))

## [0.1.99](https://github.com/shelltime/cli/compare/v0.1.98...v0.1.99) (2026-11-27)


### Features

* **cli:** add config enable/disable and show the q tip every 5th call ([#357](https://github.com/shelltime/cli/issues/357)) ([fd36fd4](https://github.com/shelltime/cli/commit/fd36fd49666d4a6a2680f4385421b5298520517f))
* **cli:** cloud sessions for Cursor and Antigravity, project-only hooks ([#359](https://github.com/shelltime/cli/issues/359)) ([2b12246](https://github.com/shelltime/cli/commit/2b12246b3fe58ef1a77913c8c8507b3ad1494b6a))
* **cli:** track Cursor and Antigravity through their hooks ([#358](https://github.com/shelltime/cli/issues/358)) ([7586334](https://github.com/shelltime/cli/commit/7586334bbb8ca6698888d9156648a8fe5364fd8b))
* **daemon:** send the git repository so projects group by repository ([#356](https://github.com/shelltime/cli/issues/356)) ([396e602](https://github.com/shelltime/cli/commit/396e602a3f258241ecf1fa97d9407d853eddff22))


### Bug Fixes

* **brew:** restart the daemon after brew install/upgrade ([#350](https://github.com/shelltime/cli/issues/350)) ([82967ff](https://github.com/shelltime/cli/commit/82967ffb3609d9bdc88aa6c2b94fe7a9d7355b08))
* **cli:** follow-ups from the [#359](https://github.com/shelltime/cli/issues/359) review ([#360](https://github.com/shelltime/cli/issues/360)) ([714fa97](https://github.com/shelltime/cli/commit/714fa97c410e59a300a8bf71c3e627f78be25fbb))
* **cli:** print one line from daemon install, uninstall and restart ([#352](https://github.com/shelltime/cli/issues/352)) ([609b4bf](https://github.com/shelltime/cli/commit/609b4bfe3cc5791a604f8190b9200ad4da75b4b9))
* **daemon:** recognize Rex as the terminal ([#355](https://github.com/shelltime/cli/issues/355)) ([1ac8def](https://github.com/shelltime/cli/commit/1ac8defca7f3fbc3744bc4f6a87fc968d3f92535))
* **daemon:** show only the quota windows the Claude plan has ([#354](https://github.com/shelltime/cli/issues/354)) ([f8de43e](https://github.com/shelltime/cli/commit/f8de43eaa7e2ae177173c73a2be9bb884481d273))


### Miscellaneous Chores

* **ci:** run workflows on GitHub-hosted runners ([#353](https://github.com/shelltime/cli/issues/353)) ([92f160f](https://github.com/shelltime/cli/commit/92f160f760f9c60bdf4c62668a93f46a299f6042))

## [0.1.98](https://github.com/shelltime/cli/compare/v0.1.97...v0.1.98) (2026-11-14)


### Bug Fixes

* **ci:** publish a release without assets when the release workflow is re-run ([#349](https://github.com/shelltime/cli/issues/349)) ([21c74ea](https://github.com/shelltime/cli/commit/21c74ea4c75bab455826f1f14dd70a6fc08af15c))


### Miscellaneous Chores

* **repo:** remove PromptPal leftovers and document Linux statusline quota ([#347](https://github.com/shelltime/cli/issues/347)) ([88c4237](https://github.com/shelltime/cli/commit/88c4237922081fd6037d4e59948a6d2536a42dc5))

## [0.1.97](https://github.com/shelltime/cli/compare/v0.1.96...v0.1.97) (2026-11-10)


### Features

* **daemon:** add `daemon restart` as an alias of `daemon reinstall` ([#339](https://github.com/shelltime/cli/issues/339)) ([8567985](https://github.com/shelltime/cli/commit/85679857eb8fa7f714d958c9af6251f2c60f16d3))


### Bug Fixes

* **ci:** load the inline comment tool up front so Claude reviews post their findings ([#340](https://github.com/shelltime/cli/issues/340)) ([5fa5855](https://github.com/shelltime/cli/commit/5fa585547998649c0f62fce56dbbf5638469af60))
* **cli:** quieter init, hooks only for the user's shells, and a setup hint ([#345](https://github.com/shelltime/cli/issues/345)) ([4412ff7](https://github.com/shelltime/cli/commit/4412ff7f6156e00371fd488051b2aef3792893c7))
* **daemon:** stop losing sync batches, plus start-time, log cleanup and regex fixes ([#342](https://github.com/shelltime/cli/issues/342)) ([b70d6a8](https://github.com/shelltime/cli/commit/b70d6a860455a61f99b050d5439089f46f3a2eca))
* **hooks:** register the bash hook functions only once ([#346](https://github.com/shelltime/cli/issues/346)) ([b612ee7](https://github.com/shelltime/cli/commit/b612ee7ed6029388526a31c241bcada9280a4b7b))
* **model:** keep the txt store's cursor from moving backwards, and speed up compaction ([#344](https://github.com/shelltime/cli/issues/344)) ([bc0e094](https://github.com/shelltime/cli/commit/bc0e094cb8e69a6423dd7eafe70805942a269872))
* **model:** stop gc and prune losing appended commands, plus exact socket timestamps ([#343](https://github.com/shelltime/cli/issues/343)) ([6cb6a89](https://github.com/shelltime/cli/commit/6cb6a897393bc59908c8eb2cb25df9541ca017c2))


### Performance Improvements

* **daemon:** overlap independent I/O on the track, sync and statusline paths ([#341](https://github.com/shelltime/cli/issues/341)) ([145b5ad](https://github.com/shelltime/cli/commit/145b5addb298055d82838e140d8bbd99b12db8df))


### Documentation

* license the CLI under MIT ([#337](https://github.com/shelltime/cli/issues/337)) ([90b8028](https://github.com/shelltime/cli/commit/90b802860ee0bc050b204d08ca764a6458f5eb29))

## [0.1.96](https://github.com/shelltime/cli/compare/v0.1.95...v0.1.96) (2026-10-24)


### Features

* **daemon:** collect only AI coding agent telemetry in Claude Code cloud sessions ([#335](https://github.com/shelltime/cli/issues/335)) ([c54f47f](https://github.com/shelltime/cli/commit/c54f47fb2100dfc54e8e6279bc90a033fd1d2f61))
* **daemon:** receive Claude Code OTEL traces and forward spans ([#332](https://github.com/shelltime/cli/issues/332)) ([babae9d](https://github.com/shelltime/cli/commit/babae9d0445af055e85e425f0f4b192a8458f24b))


### Bug Fixes

* **commands:** read grep --since/--until as local calendar days ([#334](https://github.com/shelltime/cli/issues/334)) ([c75ec6a](https://github.com/shelltime/cli/commit/c75ec6ab58600ecd7ca47ebdea30cb70ceeccbff))
* **daemon:** stop losing editor heartbeats ([#336](https://github.com/shelltime/cli/issues/336)) ([97f56aa](https://github.com/shelltime/cli/commit/97f56aa3bfa1aabe68c54a39f5238013b9224f1c))

## [0.1.95](https://github.com/shelltime/cli/compare/v0.1.94...v0.1.95) (2026-10-22)


### Features

* **daemon:** mark Claude Code cloud session telemetry ([#330](https://github.com/shelltime/cli/issues/330)) ([5d8553c](https://github.com/shelltime/cli/commit/5d8553ccd53a26cd5b2837428b6af65dae27b217))
* **model:** sign in through a Claude Code cloud network secret ([#331](https://github.com/shelltime/cli/issues/331)) ([c816342](https://github.com/shelltime/cli/commit/c816342459e32f6e9c31412b8e3132399152f182))


### Bug Fixes

* **daemon:** mask the API token in the startup config log ([#328](https://github.com/shelltime/cli/issues/328)) ([4d80820](https://github.com/shelltime/cli/commit/4d80820b0051ff9b9772939f83e315c26587104c))

## [0.1.94](https://github.com/shelltime/cli/compare/v0.1.93...v0.1.94) (2026-10-14)


### Features

* **cli:** sign in by approving on your iPhone with `auth --email` ([#326](https://github.com/shelltime/cli/issues/326)) ([34a67d9](https://github.com/shelltime/cli/commit/34a67d942eb9e62b9111b6e308e25294f18dfd29))


### Bug Fixes

* **ci:** make the Claude PR review read the diff ([#327](https://github.com/shelltime/cli/issues/327)) ([a39d654](https://github.com/shelltime/cli/commit/a39d65454ea0cd85751540855422097d106c066b))
* **cli:** make `shelltime update` detect casks, verify downloads and refresh the daemon from the new release ([#324](https://github.com/shelltime/cli/issues/324)) ([639e900](https://github.com/shelltime/cli/commit/639e9006bc53eb29619ba80357e83145a6904cdd))
* **readme:** correct install, command and privacy details ([#322](https://github.com/shelltime/cli/issues/322)) ([b285af2](https://github.com/shelltime/cli/commit/b285af2b4592534df0d2ebaec9b4a38734e65e6a))
* stop losing, duplicating, and exposing tracked commands ([#325](https://github.com/shelltime/cli/issues/325)) ([1098c98](https://github.com/shelltime/cli/commit/1098c98984f3e73a9a709cd86dd8cfff0c63a922))

## [0.1.93](https://github.com/shelltime/cli/compare/v0.1.92...v0.1.93) (2026-10-08)


### Features

* **cli:** add cc pr to link pull requests to a session via the daemon ([#318](https://github.com/shelltime/cli/issues/318)) ([d82ea6b](https://github.com/shelltime/cli/commit/d82ea6b89c27a5817132b61d4c8daf5f8aa7311c))
* **daemon:** capture the full Claude Code and Codex OTEL spec ([#320](https://github.com/shelltime/cli/issues/320)) ([cb27a72](https://github.com/shelltime/cli/commit/cb27a724020b514cbf15dfb4fb83605c5c395d5e))

## [0.1.92](https://github.com/shelltime/cli/compare/v0.1.91...v0.1.92) (2026-10-07)


### Features

* add `shelltime cc backfill` and `shelltime codex backfill` ([#312](https://github.com/shelltime/cli/issues/312)) ([8feb0bc](https://github.com/shelltime/cli/commit/8feb0bcb6742883d0232e722d0ee7fd6e381177b))
* **cli:** rebuild doctor with fix guidance, --fix, --offline and json output ([#313](https://github.com/shelltime/cli/issues/313)) ([a38c83c](https://github.com/shelltime/cli/commit/a38c83c84bb0ff37453ed2463d8c0ae3955d36cf))
* **cli:** record whether each tracked command ran over SSH ([#316](https://github.com/shelltime/cli/issues/316)) ([a5b2991](https://github.com/shelltime/cli/commit/a5b2991027681f8a8fec7ee5a47c645dc125a3cd))
* **cli:** send rich context with shelltime q ([#315](https://github.com/shelltime/cli/issues/315)) ([d9498f8](https://github.com/shelltime/cli/commit/d9498f8789d5de264e0095043cad58af5dc87690))
* **perf:** benchmark shelltime track latency on every PR and main push ([#317](https://github.com/shelltime/cli/issues/317)) ([d35492f](https://github.com/shelltime/cli/commit/d35492fbc042979d137adfd8eec997890b783885))


### Bug Fixes

* **cli:** search all rg words and send date filters in seconds ([#314](https://github.com/shelltime/cli/issues/314)) ([c8dd39c](https://github.com/shelltime/cli/commit/c8dd39cf6ad1805350ffbe5a13a1f892a64f8055))


### Build System

* **ci:** upgrade Go 1.26 to 1.27.1 ([#310](https://github.com/shelltime/cli/issues/310)) ([8e12ac1](https://github.com/shelltime/cli/commit/8e12ac120aa64ab104477a259e03152a08ec39ee))

## [0.1.91](https://github.com/shelltime/cli/compare/v0.1.90...v0.1.91) (2026-10-04)


### Bug Fixes

* **daemon:** keep daemon binary in lockstep with curl-installed CLI ([#308](https://github.com/shelltime/cli/issues/308)) ([8291ec5](https://github.com/shelltime/cli/commit/8291ec56eb2c599f6eb6bcbe22f309837b336862))

## [0.1.90](https://github.com/shelltime/cli/compare/v0.1.89...v0.1.90) (2026-10-04)


### Features

* **daemon:** sync Claude/Codex usage every 10 min only while the client is running ([#307](https://github.com/shelltime/cli/issues/307)) ([212d420](https://github.com/shelltime/cli/commit/212d4203584610745bc64dd6dfb64ecf62816305))
* **model:** add configurable http/https/socks5 proxy support ([#301](https://github.com/shelltime/cli/issues/301)) ([5311b13](https://github.com/shelltime/cli/commit/5311b135a541e6e1d3a3be91f3aa6cc2e2597347))


### Bug Fixes

* **ci:** run Claude review subagents in the foreground ([#306](https://github.com/shelltime/cli/issues/306)) ([a026971](https://github.com/shelltime/cli/commit/a026971c75cc708e91e343e3aceac584afd6d760))
* **daemon:** sync Anthropic usage without statusline activity; install CC OTEL env into settings.json ([#304](https://github.com/shelltime/cli/issues/304)) ([139c20d](https://github.com/shelltime/cli/commit/139c20d52996495e4d411420d7aa4ac117a87315))
* **hooks:** detach fish hook from the tty ([3027b19](https://github.com/shelltime/cli/commit/3027b191c4324f5fee763d0e4f2ba2c7d413d0ae))
* **hooks:** detach fish hook from the tty ([b5316cd](https://github.com/shelltime/cli/commit/b5316cdf404b726247c28150a94d954c0c2501e2))
* preserve updater permissions and remove context and input races ([#303](https://github.com/shelltime/cli/issues/303)) ([1b083b3](https://github.com/shelltime/cli/commit/1b083b3a938f3657500a33e0d4390106eae3b915))


### Code Refactoring

* **config:** remove legacy ccusage service and deprecated ccotel config ([#302](https://github.com/shelltime/cli/issues/302)) ([164ed51](https://github.com/shelltime/cli/commit/164ed5197a8427cd7a230f1d3a2312c8d81ebdf8))


### Continuous Integration

* **workflows:** move Claude Code and Claude Code Review jobs from jp-arm-oracle to ubuntu-latest ([#300](https://github.com/shelltime/cli/issues/300)) ([135d484](https://github.com/shelltime/cli/commit/135d484d4e990efe2f47cf9b4b65040aadc1bbf3))

## [0.1.89](https://github.com/shelltime/cli/compare/v0.1.88...v0.1.89) (2026-07-31)


### Bug Fixes

* **daemon:** restore Codex usage synchronization ([dac9b2a](https://github.com/shelltime/cli/commit/dac9b2a7973d7b51a6b807bd3c19ddb68c1e94aa))
* **daemon:** restore Codex usage synchronization ([70fc0fc](https://github.com/shelltime/cli/commit/70fc0fc9c2913dac8d63c6d6ae359b993b571461))

## [0.1.88](https://github.com/shelltime/cli/compare/v0.1.87...v0.1.88) (2026-06-22)


### Bug Fixes

* **ci:** migrate .goreleaser.yaml off deprecated archives/brews APIs ([fb5bcdb](https://github.com/shelltime/cli/commit/fb5bcdb27287eebae0c27b6874d04eff842915aa))
* **ci:** migrate .goreleaser.yaml off deprecated archives/brews APIs ([6b4e0d3](https://github.com/shelltime/cli/commit/6b4e0d3d5b790b437d88936057ae5bdfbc5c1bd1))
* **daemon:** handle Anthropic usage 403 from tokens missing user:profile scope ([fa744a5](https://github.com/shelltime/cli/commit/fa744a52f51c63da4d125a176e20721ec6ab058c))
* **daemon:** handle Anthropic usage 403 from tokens missing user:profile scope ([1ad47b8](https://github.com/shelltime/cli/commit/1ad47b8b2b429d55b23bc0c40a26746d1363ef62))

## [0.1.87](https://github.com/shelltime/cli/compare/v0.1.86...v0.1.87) (2026-06-21)


### Bug Fixes

* **daemon:** send claude-code User-Agent to fix persistent statusline quota 429 ([d159f34](https://github.com/shelltime/cli/commit/d159f348de521c6bc4ec7f7dbeaa27582ace2a81))
* **daemon:** send claude-code User-Agent to fix persistent statusline quota 429 ([370cdc0](https://github.com/shelltime/cli/commit/370cdc00865bec8fc74d5ecafe4e9128f7aaf633))

## [0.1.86](https://github.com/shelltime/cli/compare/v0.1.85...v0.1.86) (2026-06-18)


### Bug Fixes

* **daemon:** compare daemon paths by file identity, not string ([b05025f](https://github.com/shelltime/cli/commit/b05025f32baf14b7858cc5c1b18e611713ce9d2d))
* **daemon:** compare daemon paths by file identity, not string ([6df7780](https://github.com/shelltime/cli/commit/6df7780f3592999af0de6223665a6fdea4961787))
* **daemon:** fail closed when encryption public key fetch fails ([2bb1290](https://github.com/shelltime/cli/commit/2bb1290ec8d8e044d55243d6a322fa38d0dd916b))


### Documentation

* polish CLI documentation wording and fix stale references ([3ba427e](https://github.com/shelltime/cli/commit/3ba427ec187edae8bf34a0e40d80815d368c07a8))
* polish CLI documentation wording and fix stale references ([22eb91f](https://github.com/shelltime/cli/commit/22eb91fb77c042712e1de664052b66fc89e75a58))


### Continuous Integration

* exclude generated mocks and types from codecov coverage ([a111e54](https://github.com/shelltime/cli/commit/a111e54e7f163a120ebb99d808d9a4bfaa47563b))


### Tests

* **commands:** add coverage for grep, alias, dotfiles, gc, daemon-status, cc, doctor ([81fb17c](https://github.com/shelltime/cli/commit/81fb17ce7dd54ac5ade8a8caca0c1ef17682b013))
* **commands:** cover dotfiles record selection, codex uninstall, config-view table branches ([28e04e4](https://github.com/shelltime/cli/commit/28e04e4edea7a8faeef100a9a7a1553a1a007be3))
* **commands:** cover ls, gc, dotfiles and cc-statusline edge branches ([e23db7d](https://github.com/shelltime/cli/commit/e23db7d452b55a7f85b828465799a5e4bd653a36))
* **commands:** cover query, dotfiles/hooks, gc, track helpers, web/schema ([56af713](https://github.com/shelltime/cli/commit/56af71319b6e004124a2b5794f4a0e3698c63b4b))
* **commands:** de-flake TestTrackWithSendData cursor assertion ([e2129fa](https://github.com/shelltime/cli/commit/e2129fa994346f0250dbef81a2bc285aeacd733e))
* **daemon:** add coverage for otel processor, codex, terminal resolver, handlers, socket ([af1b768](https://github.com/shelltime/cli/commit/af1b7688370dc6f82a50e48b8825037c7a0fe00f))
* **daemon:** cover circuit-breaker marshal error, socket decode, codex sync error paths ([552b11c](https://github.com/shelltime/cli/commit/552b11c9e802b99b4d659413e4c2cb5cb7202af4))
* **daemon:** cover ratelimit parsing, heartbeat resync, terminal resolver ([53a70b6](https://github.com/shelltime/cli/commit/53a70b6da70cf156ae5eeabd4202407182891a41))
* **daemon:** cover socket client, track handler, sync encryption paths ([993aa3a](https://github.com/shelltime/cli/commit/993aa3a95d7b2eb608c3d60006f07bfe0250c9eb))
* **model:** add coverage for api senders, dotfiles, ccusage, otel env, updater ([779fa01](https://github.com/shelltime/cli/commit/779fa016695a62d6ed50b22de0d73023a5599695))
* **model:** cover circuit breaker transitions and store factory branches ([14091a4](https://github.com/shelltime/cli/commit/14091a44e57167dbda183bc3b0d3fdacafe44caa))
* **model:** cover config merge, stores, ccusage, updater, api error paths ([01d70f6](https://github.com/shelltime/cli/commit/01d70f676d596846e2f126c815625f2cfa1cb059))
* **model:** cover shell hook install/uninstall lifecycle ([ed61ec4](https://github.com/shelltime/cli/commit/ed61ec4e09a8b9448101a09d286b8edb674dbf0f))
* raise hand-written-code coverage above 80% (+ one daemon crash fix) ([a116c7b](https://github.com/shelltime/cli/commit/a116c7b0f42e96ea50e2a781e871a7d7f257a39c))

## [0.1.85](https://github.com/shelltime/cli/compare/v0.1.84...v0.1.85) (2026-06-12)


### Features

* bbolt-backed command store (daemon-owned, feature-gated) ([07544ff](https://github.com/shelltime/cli/commit/07544ffe4f5d48d34f5c364564eb93779e48b745))
* **cli:** route track events to the daemon when bolt is enabled ([2123998](https://github.com/shelltime/cli/commit/21239981707780c71512045afe647fa409404ab3))
* **cli:** serve `ls` from the daemon when bolt is enabled ([a401635](https://github.com/shelltime/cli/commit/a4016356f2a623189a4a77cb54d482f19caca589))
* **daemon:** persist track events to the bolt store ([c2dd737](https://github.com/shelltime/cli/commit/c2dd737dccd8df8a59346bc31b7e9aa48b57b8dd))
* **model:** add CommandStore abstraction with bbolt backend ([3de7b8c](https://github.com/shelltime/cli/commit/3de7b8c5faed7876f886d755f6f2860d5471788d))
* **model:** report storage engine in tracking metadata ([e5b8200](https://github.com/shelltime/cli/commit/e5b8200c26a192f20aae37506b2cfac09da50cf3))
* **model:** report storage engine in tracking metadata ([50465bd](https://github.com/shelltime/cli/commit/50465bd16704413d0f155d3132adabe025d1270d))


### Bug Fixes

* **cli:** skip txt command-file gc in bolt mode ([aedc5e1](https://github.com/shelltime/cli/commit/aedc5e1225700b482086dd296fdf1c31d072f1df))
* **daemon:** preserve curl-installer daemon as .bak instead of deleting ([7b5eecd](https://github.com/shelltime/cli/commit/7b5eecd080461a199198acb4d400a8a723824682))
* **daemon:** preserve curl-installer daemon as .bak instead of deleting ([c925450](https://github.com/shelltime/cli/commit/c9254500f2ccb6fd0c9a095f05c2722888fe1e63))
* **model:** prune synced pre commands using post-side matching ([771e371](https://github.com/shelltime/cli/commit/771e371a38b9cab5ebb4b765b4308cd4357b8379))


### Code Refactoring

* **cli:** keep track hook config-free; decide bolt in daemon ([a2372cc](https://github.com/shelltime/cli/commit/a2372ccbd45054bd8b2c66c6ae92cc27400cd011))


### Tests

* cover bolt store, tracking assembly, and track socket path ([351d37d](https://github.com/shelltime/cli/commit/351d37d2f613dfca794ef5b2a8f081d6afa6f8c9))
* cover ls file-mode path and track-handler parse errors ([62e05db](https://github.com/shelltime/cli/commit/62e05dbd2914c7004be67360d7feabe0f193acfe))

## [0.1.84](https://github.com/shelltime/cli/compare/v0.1.83...v0.1.84) (2026-05-20)


### Bug Fixes

* **daemon:** auto-download missing shelltime-daemon binary on install ([99d7f48](https://github.com/shelltime/cli/commit/99d7f484c5f67e15b0abb1845e5d31192952fd5c))
* **daemon:** auto-download shelltime-daemon when missing on install ([7b71e01](https://github.com/shelltime/cli/commit/7b71e011c019fb56dd2b1e08d1be6e471043c22a))
* **daemon:** propagate error when daemon binary not found ([5d06025](https://github.com/shelltime/cli/commit/5d06025a31b7051d79f91f4bdf9b5169ae417cf1))
* **daemon:** propagate error when daemon binary not found on reinstall ([dec5e49](https://github.com/shelltime/cli/commit/dec5e49d4f4c534069568c911caf115fa7fe6f0e))
* **daemon:** propagate FetchChecksum errors during auto-download ([ca9a087](https://github.com/shelltime/cli/commit/ca9a087d1063dd43918b4652ec0d42348ee47967))

## [0.1.83](https://github.com/shelltime/cli/compare/v0.1.82...v0.1.83) (2026-05-17)


### Features

* **commands:** add `shelltime update` self-update command ([74e4e86](https://github.com/shelltime/cli/commit/74e4e86b58a8b62bfb7a4684deb3a5cf60db0267))
* **commands:** add `shelltime update` self-update command ([865dca9](https://github.com/shelltime/cli/commit/865dca96e231bae2f086fa56947af75f465c8dac))


### Bug Fixes

* **daemon:** prefer Homebrew binary over curl-installer location ([5351071](https://github.com/shelltime/cli/commit/53510719ba1e1cb9ca752a98b002b74faab8cac3))
* **daemon:** prefer Homebrew binary over curl-installer location ([80c00a1](https://github.com/shelltime/cli/commit/80c00a16e126fe031c7a61183b6c72fe8f3d51b0))


### Reverts

* **cli:** undo PR [#273](https://github.com/shelltime/cli/issues/273) AI response parsing changes ([c2c0e2f](https://github.com/shelltime/cli/commit/c2c0e2ffb61d32a663ba89aca8cc127ed23f0030))
* **cli:** undo PR [#273](https://github.com/shelltime/cli/issues/273) AI response parsing changes ([5a30d5c](https://github.com/shelltime/cli/commit/5a30d5c055a718d55c44568dbf4cd844d05c1401))

## [0.1.82](https://github.com/shelltime/cli/compare/v0.1.81...v0.1.82) (2026-05-16)


### Features

* add Homebrew tap auto-update via GoReleaser ([a717507](https://github.com/shelltime/cli/commit/a717507402c81c42648514e0c54d289f24405644))
* **cli:** send pwd and hostname with shelltime q ([e3adc84](https://github.com/shelltime/cli/commit/e3adc84cac69bdf524d80b8caba559161f6a8222))
* **cli:** send pwd and hostname with shelltime q ([8ea0ced](https://github.com/shelltime/cli/commit/8ea0cedb6fbd400565794e0ab9d7636ca6d37ac7))
* **cli:** support Homebrew binary paths for daemon and hooks ([8e0b3ea](https://github.com/shelltime/cli/commit/8e0b3eaeac0771a96b372783cb0fbfaaf66056ae))
* **cli:** support Homebrew binary paths for daemon and hooks ([02368fb](https://github.com/shelltime/cli/commit/02368fbe0b205637d48949dbc04a37a3c2cf906e))


### Bug Fixes

* **cli:** sanitize AI command output before execution ([5373bf2](https://github.com/shelltime/cli/commit/5373bf2b76f80e8419e919bbcf6ca647190ce5db))
* **daemon:** capture additional_rate_limits from codex wham API ([9e42799](https://github.com/shelltime/cli/commit/9e42799a85fae59b5797dfc7a3421903f5a40a17))
* **model:** add 1-minute timeout and body size limit to bash-preexec download ([519ea35](https://github.com/shelltime/cli/commit/519ea35864300fc41f12b549d895920e51407143))
* **model:** handle SSE spec leading space and event prefix ([8c3fb32](https://github.com/shelltime/cli/commit/8c3fb3270e9e6d9dca1d2272881582515e8c8549))

## [0.1.81](https://github.com/shelltime/cli/compare/v0.1.80...v0.1.81) (2026-04-06)


### Bug Fixes

* **daemon:** migrate codex usage API to chatgpt.com/backend-api/wham/usage ([12cbb1f](https://github.com/shelltime/cli/commit/12cbb1fe54c0607c50227223a3786dc2a586d65a))
* **daemon:** migrate codex usage API to wham endpoint ([67b3886](https://github.com/shelltime/cli/commit/67b38867939ccf456b3a9b52e59be970230f697e))

## [0.1.80](https://github.com/shelltime/cli/compare/v0.1.79...v0.1.80) (2026-04-06)


### Bug Fixes

* **daemon:** update codex auth.json parsing to match actual file format ([9576253](https://github.com/shelltime/cli/commit/95762530a9efb8313903762c2426b213b3bcf199))
* **daemon:** update codex auth.json parsing to match actual file format ([bbb68b6](https://github.com/shelltime/cli/commit/bbb68b67066806e7babc72e9a705be04fbd389a9))

## [0.1.79](https://github.com/shelltime/cli/compare/v0.1.78...v0.1.79) (2026-04-06)


### Bug Fixes

* **daemon:** decouple codex usage sync from cc statusline ([77cd44b](https://github.com/shelltime/cli/commit/77cd44be2e2e9a66ccbaba4f5fbc95207056099f))
* **daemon:** skip codex sync when auth is unavailable ([d1b334b](https://github.com/shelltime/cli/commit/d1b334b2f1dd5ab863c374a23a343ad3a6fe90da))


### Documentation

* refresh README and AGENTS guidance ([4072a5b](https://github.com/shelltime/cli/commit/4072a5b3d9c18f2d94054b313c15ae53c8b86fae))

## [0.1.78](https://github.com/shelltime/cli/compare/v0.1.77...v0.1.78) (2026-04-06)


### Features

* **cli:** add ios dl command for App Store download link ([c6dac1a](https://github.com/shelltime/cli/commit/c6dac1aaa2b045b18a8acbbfff22a26ad5867f60))
* **cli:** add ios dl command for App Store download link ([3d1b4ad](https://github.com/shelltime/cli/commit/3d1b4adf562d76695451f99ba5b1b169f8b6cfe2))
* **daemon:** add Codex usage rate limit fetching and reporting ([16df58b](https://github.com/shelltime/cli/commit/16df58bdd1cede20f51f63def2cf1576ac13272e))

## [0.1.77](https://github.com/shelltime/cli/compare/v0.1.76...v0.1.77) (2026-03-13)


### Features

* **daemon:** add Linux support for Anthropic usage in CC statusline ([8fcbbbe](https://github.com/shelltime/cli/commit/8fcbbbeee442cb062688e198c3a992a8ba3aa4a7))


### Bug Fixes

* **model:** write .shelltime and new files directly instead of diff-merge ([7da4b4a](https://github.com/shelltime/cli/commit/7da4b4acf5ff9bf3aa66888d0c15f415267016d5))


### Code Refactoring

* **model:** add include directive support for dotfile management ([e60fd06](https://github.com/shelltime/cli/commit/e60fd0671397ca845899720ba6b892c80bb75165))

## [0.1.76](https://github.com/shelltime/cli/compare/v0.1.75...v0.1.76) (2026-03-06)


### Bug Fixes

* **cli:** surface OAuth and API errors in cc statusline quota display ([6702018](https://github.com/shelltime/cli/commit/67020183459f4bd163d09d508f6e0ca6060e8996)), closes [#250](https://github.com/shelltime/cli/issues/250)

## [0.1.75](https://github.com/shelltime/cli/compare/v0.1.74...v0.1.75) (2026-03-04)


### Features

* **daemon:** add event.kind resource attribute to OTEL processor ([4f29416](https://github.com/shelltime/cli/commit/4f2941612b85588de2df6b8f0a6545c6045c8c47))
* **daemon:** parse event.kind from OTEL log record attributes ([e175b2b](https://github.com/shelltime/cli/commit/e175b2b9a4dfe68b0dc95c2aaaab5127fab8cae9))

## [0.1.74](https://github.com/shelltime/cli/compare/v0.1.73...v0.1.74) (2026-03-01)


### Features

* **init:** auto-install CC and Codex OTEL configs during init ([add2029](https://github.com/shelltime/cli/commit/add20295f828893897c57eeb6df93130dc280854))
* **init:** auto-install CC and Codex OTEL configs during init ([9492cd9](https://github.com/shelltime/cli/commit/9492cd9782e275627309747ef8a2979625353d61))
* **model:** enable key features by default ([9970fc0](https://github.com/shelltime/cli/commit/9970fc0b5e35b3c6e30c2bd67e9002fa37739434))
* **model:** enable key features by default in config ([6808479](https://github.com/shelltime/cli/commit/680847918f62f8447c103207f03208866501e568))


### Bug Fixes

* **daemon:** include debug context in OTEL metrics log ([0f989d4](https://github.com/shelltime/cli/commit/0f989d4cba70e2714fa1ea0488fc40afd8323c76))
* **daemon:** include debug context in OTEL metrics log ([292b1cf](https://github.com/shelltime/cli/commit/292b1cf3a98cfdc32b1de429943b00b2ea12d623))

## [0.1.73](https://github.com/shelltime/cli/compare/v0.1.72...v0.1.73) (2026-02-26)


### Bug Fixes

* **daemon:** add missing codex.tool_decision event mapping ([ecd5615](https://github.com/shelltime/cli/commit/ecd561584baa76e9c6f8d2399d044405b9618b1a))
* **daemon:** use independent context for fire-and-forget anthropic usage goroutine ([790a426](https://github.com/shelltime/cli/commit/790a4269f778f74d9dcc7756ef7bc2c9052b2978))

## [0.1.72](https://github.com/shelltime/cli/compare/v0.1.71...v0.1.72) (2026-02-24)


### Features

* **daemon:** send Anthropic usage data to server ([b9b7a9e](https://github.com/shelltime/cli/commit/b9b7a9e008ec318d0d058e9561ed10708af920ec))
* **daemon:** send Anthropic usage data to server for push notifications ([45f958a](https://github.com/shelltime/cli/commit/45f958ad23b198f43c2887d10341ee3914510a7c))


### Bug Fixes

* **model:** parse server error response body in query command ([99ad1dd](https://github.com/shelltime/cli/commit/99ad1dde687b761d496ba35ba013f55a7742a76a))

## [0.1.71](https://github.com/shelltime/cli/compare/v0.1.70...v0.1.71) (2026-02-20)


### Bug Fixes

* **daemon:** prevent git index.lock conflicts during background polling ([3f94286](https://github.com/shelltime/cli/commit/3f9428640d6899cfa8f17e86c693a084a61611a2))

## [0.1.70](https://github.com/shelltime/cli/compare/v0.1.69...v0.1.70) (2026-02-15)


### Bug Fixes

* **ai:** remove verbose query result logging ([28d1ef3](https://github.com/shelltime/cli/commit/28d1ef3777d8d97b096f6a20120bd705aeafc920))

## [0.1.69](https://github.com/shelltime/cli/compare/v0.1.68...v0.1.69) (2026-02-15)


### Features

* **commands:** replace PromptPal with SSE streaming from server API ([acc0341](https://github.com/shelltime/cli/commit/acc03413622b6ef5d5ad00771158236a6d893806))
* **commands:** replace PromptPal with SSE streaming from server API ([fe09d63](https://github.com/shelltime/cli/commit/fe09d6329811f6fd62e330caec3cfc394edf608f))


### Bug Fixes

* **ai:** handle SSE data prefix without space and add query logging ([48a7f80](https://github.com/shelltime/cli/commit/48a7f8002eb9e02520d376e0d14e453419392c8d))
* **daemon:** correct retry limit and error logging in message handler ([dcea8f3](https://github.com/shelltime/cli/commit/dcea8f34a1f848b1f5be34609f57bb8fdb0b0321))
* **daemon:** resolve CPU spin and memory bloat in daemon process ([2cfda03](https://github.com/shelltime/cli/commit/2cfda03924bdf073f559a52ee1ee58179d290559))


### Code Refactoring

* **commands:** replace 12 positional params with statuslineParams struct ([c06172c](https://github.com/shelltime/cli/commit/c06172c0d4198e6b58b8eeb2379c95d79a6b4ce8))
* **commands:** replace positional params with statuslineParams struct ([566d5fd](https://github.com/shelltime/cli/commit/566d5fdd4b296288045eec672892a46116ab724d))


### Documentation

* **cc-statusline:** update docs for clickable links and new fields ([71a3574](https://github.com/shelltime/cli/commit/71a3574acc8cf9cf782bbae4599fd37d18bd7420))
* **cc-statusline:** update docs for clickable links, session tracking, and new fields ([adb54df](https://github.com/shelltime/cli/commit/adb54df1773df95afec46a4ea02d5ea7e78d6b09))
* **claude:** expand CLAUDE.md with Go version, testing patterns, daemon services, and dependencies ([214ffbc](https://github.com/shelltime/cli/commit/214ffbc270d174c0642340a6fb8b519d3b3f4c27))
* **repo:** add AGENTS contributor guide ([6655bd9](https://github.com/shelltime/cli/commit/6655bd9d53985b6f9c2cd0464810d16d02d2403a))


### Miscellaneous Chores

* **ci:** upgrade Go 1.25 to 1.26 ([53761d1](https://github.com/shelltime/cli/commit/53761d1d2f233cd36a7f145b131015402143b272))
* **ci:** upgrade Go 1.25 to 1.26 ([c92e68e](https://github.com/shelltime/cli/commit/c92e68ed5752e5481b1be6fb2fbc36ddaf5910e5))

## [0.1.68](https://github.com/shelltime/cli/compare/v0.1.67...v0.1.68) (2026-02-13)


### Bug Fixes

* **model:** remove duplicate SessionID field in CCStatuslineInput ([e82e815](https://github.com/shelltime/cli/commit/e82e815389cf898be02d10d1a93f08489fecfd9f))

## [0.1.67](https://github.com/shelltime/cli/compare/v0.1.66...v0.1.67) (2026-02-12)


### Features

* **daemon:** send session-project path mapping to server ([d594338](https://github.com/shelltime/cli/commit/d594338edf4242f92aa63aef951ba65b7b928078))
* **daemon:** send session-project path mapping to server ([d299bf4](https://github.com/shelltime/cli/commit/d299bf4692a6857d432118bea1ca8d3385b0bd49))


### Bug Fixes

* **cli:** hide quota section in statusline on Linux ([8f89d55](https://github.com/shelltime/cli/commit/8f89d55e4c48017b7b9b436cea3d6232a8ac51bd))
* **model:** use camelCase for session-project JSON tags ([ed00083](https://github.com/shelltime/cli/commit/ed000835cb1a1616cf080017bc337176f416d6ec))
* **model:** use camelCase for session-project JSON tags ([594210b](https://github.com/shelltime/cli/commit/594210ba2bd95326a24950a5815c5d2ae6fa90c3))

## [0.1.66](https://github.com/shelltime/cli/compare/v0.1.65...v0.1.66) (2026-02-10)


### Bug Fixes

* **cli:** update copyright year to 2026 ([6d6da0e](https://github.com/shelltime/cli/commit/6d6da0e6ea80453d742f9b1a09985998e5f1b6c4))

## [0.1.65](https://github.com/shelltime/cli/compare/v0.1.64...v0.1.65) (2026-02-10)


### Features

* **cli:** add clickable link to session cost in cc statusline ([46b90b2](https://github.com/shelltime/cli/commit/46b90b29714c427f17f3813c44fdfc7bee8e28ad))
* **cli:** add clickable profile link to time section in cc statusline ([dfe5346](https://github.com/shelltime/cli/commit/dfe53465b70965750ca953afe3352cb4ae79eec3))


### Bug Fixes

* **ci:** always bump patch version in release-please ([a79ca03](https://github.com/shelltime/cli/commit/a79ca036beaf70e3bc352bb13165ca9b895a0c8d))


### Documentation

* **commands:** add quota utilization section to CC statusline doc ([523d614](https://github.com/shelltime/cli/commit/523d61416a5d1b6c1dfe5fd72adaad8e96d287a6))

## [0.1.64](https://github.com/shelltime/cli/compare/v0.1.63...v0.1.64) (2026-02-06)


### Bug Fixes

* **commands:** use percentage-scale values in cc statusline tests ([9a3964e](https://github.com/shelltime/cli/commit/9a3964e54cb471116ab36350c65a0e4cb5a4690f))

## [0.1.63](https://github.com/shelltime/cli/compare/v0.1.62...v0.1.63) (2026-02-06)


### Bug Fixes

* **commands:** correct quota percentage display in cc statusline ([6505dfb](https://github.com/shelltime/cli/commit/6505dfb3087d2df34455d38e29a2ad8950899317))

## [0.1.62](https://github.com/shelltime/cli/compare/v0.1.61...v0.1.62) (2026-02-06)


### Features

* **commands:** add clickable link to quota section in cc statusline ([682d05a](https://github.com/shelltime/cli/commit/682d05a6d0b3fdddd80245daa0545f3b63ab6c07))
* **commands:** make daily cost clickable in cc statusline ([17031dd](https://github.com/shelltime/cli/commit/17031dd424b5a9956a3d6fece964faf9525b377e))
* **commands:** make daily cost clickable in cc statusline ([0ab5086](https://github.com/shelltime/cli/commit/0ab50860d03062d6111a9131b08dac0cedf142cf))
* **daemon:** add Anthropic rate limit quota to cc statusline ([ee1737c](https://github.com/shelltime/cli/commit/ee1737c82b4e25bfe7af493ec03c0bc18fb2f0ce))
* **daemon:** add Anthropic rate limit quota to cc statusline ([fa73748](https://github.com/shelltime/cli/commit/fa73748f553015eb876500c1f3198abded453fee))


### Miscellaneous Chores

* release 0.1.62 ([38813d1](https://github.com/shelltime/cli/commit/38813d117b659384050baf0c01b184fd28ac9af6))

## [0.1.61](https://github.com/shelltime/cli/compare/v0.1.60...v0.1.61) (2026-01-13)


### Bug Fixes

* **daemon:** improve terminal/multiplexer process name matching ([16cf5d9](https://github.com/shelltime/cli/commit/16cf5d98b2cc46f88d2be2cb8d809cda28a50ce6))

## [0.1.60](https://github.com/shelltime/cli/compare/v0.1.59...v0.1.60) (2026-01-10)


### Bug Fixes

* **daemon:** add per-CWD git info cache for cc statusline ([863689b](https://github.com/shelltime/cli/commit/863689b09add6b780ff7a257e7e8e15579a77149))
* **daemon:** add per-CWD git info cache for cc statusline ([38a75d9](https://github.com/shelltime/cli/commit/38a75d99e4a751e9c509a4fd124d86649d9693b7))
* **stloader:** slow down shine animation interval for better UX ([284460e](https://github.com/shelltime/cli/commit/284460e8a262d2dd815760cb619bbeae36f16928))
* **stloader:** slow down shine animation interval for better UX ([1103fb3](https://github.com/shelltime/cli/commit/1103fb3d00e21f4671f66b2c560f05f44dc6c960))

## [0.1.59](https://github.com/shelltime/cli/compare/v0.1.58...v0.1.59) (2026-01-06)


### Bug Fixes

* **cc:** align statusline input struct with Claude Code JSON format ([e6bb0b1](https://github.com/shelltime/cli/commit/e6bb0b1f630c3d10bbb7510c49630a3dbf80a2ed))

## [0.1.58](https://github.com/shelltime/cli/compare/v0.1.57...v0.1.58) (2026-01-06)


### Bug Fixes

* **daemon:** cache git info to avoid cc statusline timeout ([a21a427](https://github.com/shelltime/cli/commit/a21a42704332c8695c262a359c9b18726d74dce3))
* **daemon:** cache git info to avoid cc statusline timeout ([e6dd38f](https://github.com/shelltime/cli/commit/e6dd38fbaaaa835d326a63e616b99e8b75172610))


### Code Refactoring

* **daemon:** fetch git info in timer loop instead of on-demand ([0a4c29b](https://github.com/shelltime/cli/commit/0a4c29b57c80cdd2bbd703732162033f4dfa1503))


### Documentation

* **cc:** add git branch info to statusline documentation ([869ea38](https://github.com/shelltime/cli/commit/869ea38b9dd06b881945f35d98f4d710bfe1dd86))


### Continuous Integration

* **workflows:** migrate all runners to self-hosted jp-arm-oracle ([40aba69](https://github.com/shelltime/cli/commit/40aba697d2b696579aa2b6bc782ee04b37f66d49))
* **workflows:** migrate all runners to self-hosted jp-arm-oracle ([0adbc8c](https://github.com/shelltime/cli/commit/0adbc8cf1dc4cd48664b8972e7d180b199a92a22))
* **workflows:** switch from self-hosted to ubuntu-latest runner ([2719964](https://github.com/shelltime/cli/commit/2719964a810dd750e6a2ccae639e4686f77cfcb0))
* **workflows:** switch from self-hosted to ubuntu-latest runner ([f7dc6c3](https://github.com/shelltime/cli/commit/f7dc6c3d819a1b9bb2a31c571100a1d773a345b3))

## [0.1.57](https://github.com/shelltime/cli/compare/v0.1.56...v0.1.57) (2026-01-06)


### Features

* **cc:** add git branch and dirty status to statusline ([a972290](https://github.com/shelltime/cli/commit/a972290a47a102ee7c2e4b41f599c8802c2d8d69))
* **cc:** add git branch and dirty status to statusline ([fadef4b](https://github.com/shelltime/cli/commit/fadef4b1defb263d1915c66a36931e9dde393d67))
* **track:** add terminal tracking via PPID resolution ([fa5227a](https://github.com/shelltime/cli/commit/fa5227abcb3af8809928494bde76296a97bd4559))
* **track:** add terminal tracking via PPID resolution ([0aa8267](https://github.com/shelltime/cli/commit/0aa82678cb4e671ef78299b320508c19fe379c6e))


### Bug Fixes

* **cc:** update statusline tests for new git info parameters ([5c38a67](https://github.com/shelltime/cli/commit/5c38a67a686ff24e1d1e92575791eda6c351c661))


### Code Refactoring

* **track:** split terminal field into terminal and multiplexer ([c38b9c0](https://github.com/shelltime/cli/commit/c38b9c0f51dfd06f2061cb1133a0b78adfd7da51))


### Miscellaneous Chores

* release 0.1.57 ([fde361e](https://github.com/shelltime/cli/commit/fde361e5ef19b3ed02e9a3c90ee7016837f319c0))

## [0.1.56](https://github.com/shelltime/cli/compare/v0.1.55...v0.1.56) (2026-01-04)


### Features

* **statusline:** add total AI agent time to CC statusline display ([2e0901f](https://github.com/shelltime/cli/commit/2e0901f36fa37eefd25abc5b03be9aa8ac49d3f4))
* **statusline:** add total AI agent time to CC statusline display ([bed4581](https://github.com/shelltime/cli/commit/bed45814b25969b72571d84c6e4f549043808b40))


### Miscellaneous Chores

* release 0.0.56 ([e2ec9c6](https://github.com/shelltime/cli/commit/e2ec9c682f62f073e13549ab08cb5b5db77bcb6f))
* release 0.1.56 ([1be6ade](https://github.com/shelltime/cli/commit/1be6ade6a61d6c4ed621410a334e82de7a7b9b1e))

## [0.1.55](https://github.com/shelltime/cli/compare/v0.1.54...v0.1.55) (2026-01-04)


### Bug Fixes

* **daemon:** convert cc_info timestamps to UTC before sending to server ([c0dd522](https://github.com/shelltime/cli/commit/c0dd522d4d948d0b5ac670d9a083d6bd2d04f748))
* **daemon:** convert cc_info timestamps to UTC before sending to server ([1b7b417](https://github.com/shelltime/cli/commit/1b7b417ddf7c19dbb0735cbac3c79080f802e4c3))

## [0.1.54](https://github.com/shelltime/cli/compare/v0.1.53...v0.1.54) (2026-01-04)


### Documentation

* add Claude Code statusline integration guide to README ([7f9e16c](https://github.com/shelltime/cli/commit/7f9e16c3413cafd1ba2f0235995e076c893a40e0))

## [0.1.53](https://github.com/shelltime/cli/compare/v0.1.52...v0.1.53) (2026-01-04)


### Features

* **cli:** add config view command with JSON output support ([f403167](https://github.com/shelltime/cli/commit/f403167ae994f36c81c4a7d9ce901e862e6d86ac))
* **cli:** add config view command with JSON output support ([f4f8fb9](https://github.com/shelltime/cli/commit/f4f8fb90eb0cb40957443ace05a11e399cb3d04f))


### Bug Fixes

* **daemon:** resolve race condition in cc_info timer startup ([0e89dd0](https://github.com/shelltime/cli/commit/0e89dd0b572f2d5cd819459ccb2b8ab6c39e2e0f))


### Miscellaneous Chores

* release 0.1.53 ([bdd34fe](https://github.com/shelltime/cli/commit/bdd34fe19491d1140f8567cff72acd01f073fd7c))


### Styles

* **commands:** apply go fmt formatting ([b8d3b91](https://github.com/shelltime/cli/commit/b8d3b919a38d15e15811db290d5fb5e66438f0e0))

## [0.1.52](https://github.com/shelltime/cli/compare/v0.1.51...v0.1.52) (2026-01-04)


### Features

* **cc:** add statusline command for Claude Code integration ([ed80256](https://github.com/shelltime/cli/commit/ed8025699411715bced935fea040ad882e1abea7))
* **cc:** add statusline command for Claude Code integration ([0cd5c4a](https://github.com/shelltime/cli/commit/0cd5c4a4b12fe4f441663c675371d3e3fae3f630))
* **cli:** add loading spinner to grep command ([e6462eb](https://github.com/shelltime/cli/commit/e6462eb015e2b5bea04957eb5efa5e45f5c766b3))
* **cli:** add rg/grep command for searching synced commands ([8a55de2](https://github.com/shelltime/cli/commit/8a55de22543798d76dcc432d9598e8bf3606ac46))
* **cli:** add rg/grep command for searching synced commands ([c883a27](https://github.com/shelltime/cli/commit/c883a274c612000e4743171796d5521b6e74c4f8))
* **cli:** display API errors in grep output format ([69b7ec8](https://github.com/shelltime/cli/commit/69b7ec84652afe8407e8e6fc16bee71d8a22c9bd))
* **daemon:** add cc_info socket handler with lazy timer for statusline ([8dac5fb](https://github.com/shelltime/cli/commit/8dac5fb4d8a83d03e3af3e705fc7b98c69c93905))
* **stloader:** add terminal spinner package with shining text effect ([a9f7747](https://github.com/shelltime/cli/commit/a9f774719d87a87732b7fe6a0b92093506227f79))
* **stloader:** add terminal spinner package with shining text effect ([736dc83](https://github.com/shelltime/cli/commit/736dc83059447ce55985f82b0887d895e1a71cf0))


### Bug Fixes

* **cc:** include output tokens in context calculation ([b994613](https://github.com/shelltime/cli/commit/b994613b4edd85798e367e3041d01c7530fd366c))
* **cli:** use cursor-based pagination for grep command ([96816c3](https://github.com/shelltime/cli/commit/96816c31fa6de75f72f07bf4f2e9793a181d243d))
* **stloader:** address PR review comments ([5d37a52](https://github.com/shelltime/cli/commit/5d37a523ab9ca01ccb9feff2361e87f7068757ad))
* **test:** correct path handling and mock setup in test files ([2e5a1eb](https://github.com/shelltime/cli/commit/2e5a1ebcc947ffc88a9502a56b3badb00d732b12))


### Code Refactoring

* **cli:** split grep command API into model package ([523ca67](https://github.com/shelltime/cli/commit/523ca672bcad508d065e478099adb7a26564bef0))
* **commands:** replace briandowns/spinner with stloader ([5f336b8](https://github.com/shelltime/cli/commit/5f336b84c4e7d2b2b602ef39ed2613b9fd84d8f5))


### Miscellaneous Chores

* release 0.1.52 ([0737e79](https://github.com/shelltime/cli/commit/0737e79e2a60b7196d287608d24babe0e4ddeb43))


### Tests

* add comprehensive test coverage for model, daemon, and commands packages ([1945bb2](https://github.com/shelltime/cli/commit/1945bb238cb122494b4e943513e269d8c3a6f2c3))
* **daemon:** add comprehensive tests for cc_info statusline feature ([fb6be48](https://github.com/shelltime/cli/commit/fb6be48bc2c6f11ce659447b238e2a10e86bbb90))

## [0.1.51](https://github.com/shelltime/cli/compare/v0.1.50...v0.1.51) (2026-01-02)


### Code Refactoring

* **model:** remove config discovery log statement ([b516a06](https://github.com/shelltime/cli/commit/b516a06e387d13c1c2e36a86c2b89ff2e3a4777e))
* **model:** remove config discovery log statement ([9437ebe](https://github.com/shelltime/cli/commit/9437ebef3062280422ca5f89e1244dd411ef9b6c)), closes [#184](https://github.com/shelltime/cli/issues/184)

## [0.1.50](https://github.com/shelltime/cli/compare/v0.1.49...v0.1.50) (2026-01-01)


### Features

* **cli:** add OpenAI Codex OTEL integration support ([7ea24ba](https://github.com/shelltime/cli/commit/7ea24bad334312a66cabd4b8cff4e431b20be32c))
* **cli:** add OpenAI Codex OTEL integration support ([c6ec301](https://github.com/shelltime/cli/commit/c6ec30132b23553263c73a9fcc88c1b7d15a4b97))
* **daemon:** add complete Codex OTEL field support ([f464cb7](https://github.com/shelltime/cli/commit/f464cb78356616daa27c500feb53d413d7f0b755))
* **daemon:** add missing Codex OTEL fields and aliases ([f7615c5](https://github.com/shelltime/cli/commit/f7615c589e45bee65ce153d7194c46f4cfa032fd))
* **daemon:** add OTEL support for OpenAI Codex CLI ([22564ae](https://github.com/shelltime/cli/commit/22564ae2c57b28d65e485302a288407f2702e476))


### Bug Fixes

* **model:** add backward compatibility for deprecated ccotel config key ([e95bd0b](https://github.com/shelltime/cli/commit/e95bd0b5e3f38ed89a6c321adc839fb3a4cd7f71))
* **model:** add backward compatibility for deprecated ccotel config key ([19e98c0](https://github.com/shelltime/cli/commit/19e98c06d0dd3b6a19a2dc83eea3e327ea44e5ca))


### Code Refactoring

* **daemon:** rename CCOtel to AICodeOtel for improved clarity ([d763a94](https://github.com/shelltime/cli/commit/d763a94769352a0a369a1f6f60dfcf8402f13bdd))


### Documentation

* **config:** convert all configuration examples from TOML to YAML ([b3846cf](https://github.com/shelltime/cli/commit/b3846cf73e98c3055684d0c56faa81e5080beeda))
* **config:** convert all configuration examples from TOML to YAML ([46db14c](https://github.com/shelltime/cli/commit/46db14c50fec0984eacd19139abebbc0b105003c))


### Miscellaneous Chores

* release 0.1.50 ([0a810ff](https://github.com/shelltime/cli/commit/0a810ffbca414d94c7a1fe695797fc632575731c))

## [0.1.49](https://github.com/shelltime/cli/compare/v0.1.48...v0.1.49) (2025-12-28)


### Code Refactoring

* **model:** add omitempty tags to config struct fields ([fc590ea](https://github.com/shelltime/cli/commit/fc590ea44aa453e799d8efed700b9090e2e0438b))

## [0.1.48](https://github.com/shelltime/cli/compare/v0.1.47...v0.1.48) (2025-12-28)


### Bug Fixes

* **config:** make endpoints optional and use relative schema path ([31f2565](https://github.com/shelltime/cli/commit/31f2565028f745368a8bbe612cf74651bb0ab51b))
* **config:** make endpoints optional and use relative schema path ([35ffcde](https://github.com/shelltime/cli/commit/35ffcde728f5bce5a0516fd0ac10642d10a07685))
* **daemon:** add acknowledgment response for heartbeat messages ([d4a2ed9](https://github.com/shelltime/cli/commit/d4a2ed9150dbc32ecb109d7048a1f283d9da1062))
* **daemon:** add acknowledgment response for heartbeat messages ([4bcd308](https://github.com/shelltime/cli/commit/4bcd30810119d16cac953d5776bc39608f2f6df6))

## [0.1.47](https://github.com/shelltime/cli/compare/v0.1.46...v0.1.47) (2025-12-28)


### Features

* **auth:** add schema header to generated YAML config ([9b218ca](https://github.com/shelltime/cli/commit/9b218ca6539486bc3926fa6ec69b81b2f71b1008))
* **auth:** generate local JSON schema on init ([9a4d888](https://github.com/shelltime/cli/commit/9a4d8886cd68c5d95eb3e26caa2f6f1bbcc7135b))
* **codeTracking:** add custom apiEndpoint and token configuration ([7198a07](https://github.com/shelltime/cli/commit/7198a07942fbd9acd7b5f30f90a7bd1f32284dbd))
* **codeTracking:** add custom apiEndpoint and token configuration ([fd8ce21](https://github.com/shelltime/cli/commit/fd8ce21e944c8eb68385d14dcdeb2d1d30b82c25))
* **config:** add YAML config support with JSON schema generation ([6225ec4](https://github.com/shelltime/cli/commit/6225ec4b163cb9fc4ad72761e755105781adf282))
* **config:** add YAML config support with JSON schema generation ([2b7c909](https://github.com/shelltime/cli/commit/2b7c909c9ec7767b32b5b129f69ce5bd60d12738))


### Bug Fixes

* **auth:** generate YAML config instead of TOML on init ([addddfc](https://github.com/shelltime/cli/commit/addddfcad07bb12dc18aa2fb5cfd183f09fcd862))
* **types:** use capitalized TOML tags for backward compatibility ([129c9a4](https://github.com/shelltime/cli/commit/129c9a46f159b283dd09c28346baa53e08f4c38e))


### Miscellaneous Chores

* release 0.1.47 ([edb803d](https://github.com/shelltime/cli/commit/edb803d6a7d3b5e657bcd271c426a62028b227d1))

## [0.1.46](https://github.com/shelltime/cli/compare/v0.1.45...v0.1.46) (2025-12-27)


### Bug Fixes

* **daemon:** set XDG_RUNTIME_DIR for systemctl --user commands on Linux ([5cba371](https://github.com/shelltime/cli/commit/5cba37131d102c827ad7786e244daa83bb752e78))
* **daemon:** set XDG_RUNTIME_DIR for systemctl --user commands on Linux ([22fa970](https://github.com/shelltime/cli/commit/22fa970aea373cb2c2f4bcf76fac1cbdd5ab260c))
* **model:** add nil check in FindClosestCommand to prevent panic ([7d2ba1d](https://github.com/shelltime/cli/commit/7d2ba1d0b4c7b2ad995ce8ff32573745332d2827))

## [0.1.45](https://github.com/shelltime/cli/compare/v0.1.44...v0.1.45) (2025-12-26)


### Bug Fixes

* **daemon:** fix Linux systemd service template rendering ([3647289](https://github.com/shelltime/cli/commit/3647289c3f8722f9d58ad7885d74eaef9c1d62b3))

## [0.1.44](https://github.com/shelltime/cli/compare/v0.1.43...v0.1.44) (2025-12-25)


### Bug Fixes

* **daemon:** handle bool values sent as strings in OTEL processor ([4134b61](https://github.com/shelltime/cli/commit/4134b618a8fba8f6140eea152a5d926f4c46ff51))
* **daemon:** handle bool values sent as strings in OTEL processor ([1e8fc8f](https://github.com/shelltime/cli/commit/1e8fc8fe8b18cb501f1d382f9191ef8dade45666))

## [0.1.43](https://github.com/shelltime/cli/compare/v0.1.42...v0.1.43) (2025-12-25)


### Features

* **daemon:** add socket-based status query with uptime tracking ([59e5d9a](https://github.com/shelltime/cli/commit/59e5d9aa30db4c21605a80e43fb290c450f0f267))
* **daemon:** add version command with config debug info ([a31d021](https://github.com/shelltime/cli/commit/a31d021173d6f957add7f01bf1dca257be5a7063))
* **daemon:** add version command with config debug info ([e9344c4](https://github.com/shelltime/cli/commit/e9344c49ea8086e545bece6631d2a4ad6a213b8d))
* **daemon:** display CCOtel debug config in status command ([1ace77e](https://github.com/shelltime/cli/commit/1ace77e32929abd8a65a69fb0f2052ffd6a0c970))
* **daemon:** display CCOtel debug config in status command ([2a91532](https://github.com/shelltime/cli/commit/2a9153269eaa6c897d96109bc6163c9defa179d7))


### Bug Fixes

* **daemon:** add debug flag to CCOtel logs debug message ([c7cdfd4](https://github.com/shelltime/cli/commit/c7cdfd4166e4e9de9e07a1d51f1444304071b055))
* **docs:** correct default grpcPort value to 54027 ([3d75da3](https://github.com/shelltime/cli/commit/3d75da3d1948a4f5343d07a306f9bf462141793e))
* **model:** normalize CCOtel debug flag to use consistent truthy variable ([6c5b6a5](https://github.com/shelltime/cli/commit/6c5b6a5af7eef8b6df2c4b66b0854bcb45aa2342))


### Documentation

* **config:** add comprehensive configuration documentation ([e9f1fb7](https://github.com/shelltime/cli/commit/e9f1fb7a41d3577be31173dc71a3b0e494ea6f10))
* **config:** add comprehensive configuration documentation ([5a2d694](https://github.com/shelltime/cli/commit/5a2d694048c9280c7b1285c30816a26a9c0afdcd))


### Miscellaneous Chores

* release 0.1.43 ([1afb762](https://github.com/shelltime/cli/commit/1afb7627557a251a28917009ca7aaa4b910f691a))

## [0.1.42](https://github.com/shelltime/cli/compare/v0.1.41...v0.1.42) (2025-12-25)


### Features

* **ccotel:** add debug config for raw JSON output ([86893b0](https://github.com/shelltime/cli/commit/86893b0ad330aa3979e3464cb577bf9fff3c6b57))
* **ccotel:** add debug config for raw JSON output ([fb5e9b5](https://github.com/shelltime/cli/commit/fb5e9b56945363df6c562e82af264c24c94aa2db))
* **daemon:** add circuit breaker for sync handler ([0e1cc16](https://github.com/shelltime/cli/commit/0e1cc164d6718a61c75cc6d3baa21a8d8a71aeb9))
* **daemon:** add circuit breaker for sync handler ([30dd270](https://github.com/shelltime/cli/commit/30dd270da3da8b027c305e7413a61de7ea21f3c9))
* **daemon:** add coding heartbeat tracking with offline persistence ([f3f61bf](https://github.com/shelltime/cli/commit/f3f61bf41bfd67b43098272ba855a7a8179d2c9e))
* **daemon:** add coding heartbeat tracking with offline persistence ([a65e336](https://github.com/shelltime/cli/commit/a65e3367e0e8f33186f1f4a5318648a81b397e6d))
* **daemon:** add daily cleanup timer service for large log files ([c6d7429](https://github.com/shelltime/cli/commit/c6d742971c6161ce28e577afbc5b612ed053bf6a))
* **daemon:** add daily cleanup timer service for large log files ([723e1f8](https://github.com/shelltime/cli/commit/723e1f8935dda581290aef3966d5cba7ec014e5b))
* **daemon:** add status subcommand ([592954d](https://github.com/shelltime/cli/commit/592954d701a579ad4012cfff7d525b5d8fa66f5f))
* **daemon:** add status subcommand ([0e71436](https://github.com/shelltime/cli/commit/0e71436c6b6acc14eb7d353524a9177f1feb2192))
* **model:** add cache support to ConfigService with skip option ([b86fa51](https://github.com/shelltime/cli/commit/b86fa51d5d9efd5556747d280646f2a456043e77))


### Bug Fixes

* **config:** add missing merge logic for CodeTracking and LogCleanup ([6cbbcb3](https://github.com/shelltime/cli/commit/6cbbcb32917335de448f9072f4f6a79e4bfe27e8))
* **gc:** add nil check when processing post commands ([7aa6099](https://github.com/shelltime/cli/commit/7aa60997bd2b082689c4a10423337019c0f329d4))
* **model:** use template variable for binary path in Linux service file ([957afb9](https://github.com/shelltime/cli/commit/957afb9e43caaba74b9bb7370184ab6f4661c101)), closes [#152](https://github.com/shelltime/cli/issues/152)
* **test:** add LogCleanup to mocked config in track_test ([af725dd](https://github.com/shelltime/cli/commit/af725dda54abf243c70092842e2fc9a0a5fa31af))


### Code Refactoring

* **cli:** rename init command to auth and add new init orchestrator ([5373104](https://github.com/shelltime/cli/commit/5373104c586aea40a0290538bb186a185c3defc8))
* **cli:** rename init command to auth and add new init orchestrator ([cdb6faf](https://github.com/shelltime/cli/commit/cdb6faf024fbd966cb3f8756b211f79d43771b0b))
* **gc:** use path helpers and add automatic large log cleanup ([dc03563](https://github.com/shelltime/cli/commit/dc0356334f16c11f15b7983192f269585db254b7))
* **gc:** use path helpers and add automatic large log cleanup ([0cf2e17](https://github.com/shelltime/cli/commit/0cf2e17c33ba6b20065e5dacb27c73679b30fc2e))
* **logging:** replace logrus with stdlib slog and add path helpers ([03f7962](https://github.com/shelltime/cli/commit/03f7962b72c66f6d257c6ee5dceb28f536d722a7))
* **logging:** replace logrus with stdlib slog and add path helpers ([6144805](https://github.com/shelltime/cli/commit/6144805b4b63527574cfd3a834e034face533b27))
* **model:** move circuit breaker to model package with tests ([bb37156](https://github.com/shelltime/cli/commit/bb37156f57a7ed516195d968138c0ca87246294e))
* **model:** use filepath.Join for cross-platform path handling ([b6e8bf6](https://github.com/shelltime/cli/commit/b6e8bf6f4ed5c045255a8eb931a9c2d2b5043df1))


### Documentation

* **claude:** improve CLAUDE.md with architecture details ([79ffaa9](https://github.com/shelltime/cli/commit/79ffaa9634ea8530b6b3cf476ecfe74bebda94ca))
* **claude:** improve CLAUDE.md with architecture details ([abbca7c](https://github.com/shelltime/cli/commit/abbca7cc75fad78da82085ee26b85eb369cbabd3))


### Miscellaneous Chores

* release 0.1.42 ([7d2fa44](https://github.com/shelltime/cli/commit/7d2fa4442aa79ec46bbeabc9606a514c30e92171))


### Continuous Integration

* **release:** include all commit types in changelog ([a064fbc](https://github.com/shelltime/cli/commit/a064fbc1eed8fa09d60476d146baee5616772a2e))


### Tests

* **config:** add tests for LogCleanup and CodeTracking config ([8055c17](https://github.com/shelltime/cli/commit/8055c177e3bd618a7ce1dc6545754de1b658488f))

## [0.1.41](https://github.com/shelltime/cli/compare/v0.1.40...v0.1.41) (2025-12-19)


### Features

* **ccotel:** add pwd to OTEL_RESOURCE_ATTRIBUTES ([38a5570](https://github.com/shelltime/cli/commit/38a5570ec651395d85a23f8416e5f373c5a827a0))
* **otel:** add pwd (present working directory) to resource attributes ([b718667](https://github.com/shelltime/cli/commit/b71866762f2af3b037a9ae33204e3af937823d99))


### Miscellaneous Chores

* release 0.1.41 ([1197b53](https://github.com/shelltime/cli/commit/1197b535b6102af38fa924fce93e090787d5bf65))

## [0.1.40](https://github.com/shelltime/cli/compare/v0.1.39...v0.1.40) (2025-12-17)


### Bug Fixes

* **otel:** correctly map type attribute based on metric type ([42feaec](https://github.com/shelltime/cli/commit/42feaecf4babc1ed91074d8acb7b0d24d03b6360))

## [0.1.39](https://github.com/shelltime/cli/compare/v0.1.38...v0.1.39) (2025-12-16)


### Bug Fixes

* **otel:** add missing WSL version, prompt, and tool parameters tracking ([67d6b01](https://github.com/shelltime/cli/commit/67d6b01f101200a8033d4cee49d36cb2d644fb5f))

## [0.1.38](https://github.com/shelltime/cli/compare/v0.1.37...v0.1.38) (2025-12-16)


### Features

* **otel:** add complete OTEL configuration fields ([9eaf222](https://github.com/shelltime/cli/commit/9eaf2220de3b5bcc8d927c739c21bf4b997ff862))
* **otel:** add complete OTEL configuration fields to cc install/uninstall ([cda5dce](https://github.com/shelltime/cli/commit/cda5dceada30a4b45a53ca6364ef00f0dd26196d)), closes [#142](https://github.com/shelltime/cli/issues/142)


### Miscellaneous Chores

* release 0.1.38 ([cca2729](https://github.com/shelltime/cli/commit/cca2729846520b2b754f85c6c87daec700eb1db3))

## [0.1.37](https://github.com/shelltime/cli/compare/v0.1.36...v0.1.37) (2025-12-15)


### Features

* **cli:** add cc install command for Claude Code OTEL setup ([cb252ce](https://github.com/shelltime/cli/commit/cb252ce271b08319e6a711dab78dba2426a226ce))
* **daemon:** add Claude Code OTEL v2 passthrough collector ([7b4f728](https://github.com/shelltime/cli/commit/7b4f728720ab7d99e09f3d98d98af712916c1ce2))
* **daemon:** add Claude Code OTEL v2 passthrough collector ([8abfaff](https://github.com/shelltime/cli/commit/8abfaff46deedac40d5678b938d3eed461dbd520))


### Miscellaneous Chores

* release 0.1.37 ([448ad8c](https://github.com/shelltime/cli/commit/448ad8c26e7bea59b74a7e3c4fe700e89aabfbea))

## [0.1.36](https://github.com/shelltime/cli/compare/v0.1.35...v0.1.36) (2025-12-12)


### Features

* **ai:** add configurable tips display via showTips config ([19e37ca](https://github.com/shelltime/cli/commit/19e37ca416810f84faa4c9e9a14458c001a5ea9b))
* **ai:** add configurable tips display via showTips config ([6ae6e25](https://github.com/shelltime/cli/commit/6ae6e25eebe7017402c3ee43c47ca0bae8002dd4))


### Bug Fixes

* **daemon:** base64 encode encrypted track data for JSON transport ([4c85b8b](https://github.com/shelltime/cli/commit/4c85b8b02b9193b146ef5e41c37b51389da16118))
* **daemon:** base64 encode encrypted track data for JSON transport ([6ecf465](https://github.com/shelltime/cli/commit/6ecf4652414ba87a907a378b6df3e0002650a5c6))
* **daemon:** use gui domain instead of deprecated user domain for launchctl ([2381253](https://github.com/shelltime/cli/commit/2381253999ca7e5c40c2863ab0d1362aa8c4fe33))
* **daemon:** use gui domain instead of deprecated user domain for launchctl ([c5e132e](https://github.com/shelltime/cli/commit/c5e132eecd7c474d632c3ff997e47ecea5e85215))


### Miscellaneous Chores

* release 0.1.36 ([a30e94b](https://github.com/shelltime/cli/commit/a30e94be047c63ce376d6f3705936e31e9f01470))

## [0.1.35](https://github.com/shelltime/cli/compare/v0.1.34...v0.1.35) (2025-10-06)


### Bug Fixes

* **daemon:** replace hardcoded username with $USER in systemd service ([2610348](https://github.com/shelltime/cli/commit/2610348aa18be701c2dbb2bb228d81fe10343486))
* **daemon:** replace hardcoded username with $USER in systemd service ([964538c](https://github.com/shelltime/cli/commit/964538c7c6ebc90c2f024e163edf39e85fe05c00))

## [0.1.34](https://github.com/shelltime/cli/compare/v0.1.33...v0.1.34) (2025-10-05)


### Features

* **daemon:** update service descriptors for systemd and launchctl ([356f6d1](https://github.com/shelltime/cli/commit/356f6d1069ed7686d7c5a82b419f692eb19d3421))
* **daemon:** update service descriptors for systemd and launchctl ([ea63e31](https://github.com/shelltime/cli/commit/ea63e31dc475a259031de0036a08221e9c35ab85))


### Miscellaneous Chores

* release 0.1.34 ([6206d21](https://github.com/shelltime/cli/commit/6206d21e996dcaaa2b7dee06b04d24bdfedd93f5))

## [0.1.33](https://github.com/shelltime/cli/compare/v0.1.32...v0.1.33) (2025-10-05)


### Bug Fixes

* **model:** use user shell for ccusage command execution ([a3a0d96](https://github.com/shelltime/cli/commit/a3a0d96a85c92df98e7bfde960e6c7f242c32303))
* **model:** use user shell for ccusage command execution ([3212ab9](https://github.com/shelltime/cli/commit/3212ab968388c9fed82e619c5a3b07e4352929c7))

## [0.1.32](https://github.com/shelltime/cli/compare/v0.1.31...v0.1.32) (2025-10-05)


### Bug Fixes

* **commands:** resolve query command test flakiness ([f7bf69d](https://github.com/shelltime/cli/commit/f7bf69d3d4dcf74f9485ab908ec0c9a7c1ddba92))
* **commands:** update test assertions for auto-run commands ([781a832](https://github.com/shelltime/cli/commit/781a83237d4a519b46450439ed792e904b9d01e1))
* **model:** add --yes flag to npx ccusage command ([971c6e6](https://github.com/shelltime/cli/commit/971c6e6ea913a691f41a6d8bfab092ce4a28f6c1))
* **model:** add --yes flag to npx ccusage command ([88f2d49](https://github.com/shelltime/cli/commit/88f2d49b9f93a184a58ff51a61ea8293ad74acca)), closes [#125](https://github.com/shelltime/cli/issues/125)

## [0.1.31](https://github.com/shelltime/cli/compare/v0.1.30...v0.1.31) (2025-10-04)


### Bug Fixes

* **commands:** resolve flaky track test assertion ([0da55b7](https://github.com/shelltime/cli/commit/0da55b78f4d1068fcfad1c8b1535936e95dcd9d5))

## [0.1.30](https://github.com/shelltime/cli/compare/v0.1.29...v0.1.30) (2025-10-04)


### Features

* **daemon:** support user-scope systemd service installation on Linux ([3b1b2a5](https://github.com/shelltime/cli/commit/3b1b2a5473e8a19a5a17e037f64c1ccbfa9f11b1))
* **daemon:** support user-scope systemd service installation on Linux ([c1aaa9f](https://github.com/shelltime/cli/commit/c1aaa9f5c8b2c6221e4ce61765fd64cbe554b37d))
* **model:** remove msgpack support and replace with JSON ([6a8229e](https://github.com/shelltime/cli/commit/6a8229ec11d2d7d55552dae24dddd00493f8cb94))
* remove msgpack support and replace with JSON ([64a87e7](https://github.com/shelltime/cli/commit/64a87e7757259db45fa6b7ca64c616b9fba99097))


### Bug Fixes

* **model:** enhance lookPath with shell which command fallback ([46bf6a3](https://github.com/shelltime/cli/commit/46bf6a3a2abe186a7599e3478c9962f084d11d69))


### Miscellaneous Chores

* release 0.1.30 ([0a2b6bb](https://github.com/shelltime/cli/commit/0a2b6bb36f1e685d074d181d04fbac192bb5e411))

## [0.1.29](https://github.com/shelltime/cli/compare/v0.1.28...v0.1.29) (2025-10-02)


### Bug Fixes

* **handshake:** update Content-Type header to application/json ([d0875ae](https://github.com/shelltime/cli/commit/d0875ae2caefbd89f4fc2d8236ff2d49171e5c56))
* **model:** add fnm support to custom lookPath ([7861724](https://github.com/shelltime/cli/commit/78617246fb9a609c9b1a39c0c6438eb14ced0014))
* **model:** implement custom lookPath for node package managers ([63020ad](https://github.com/shelltime/cli/commit/63020ad3fb5ba1a238f09400ec96a5c01e700eca))
* **model:** implement custom lookPath for node package managers ([dd10653](https://github.com/shelltime/cli/commit/dd10653fef8dcb5b7f73fa8b5b602c9deafe50cc)), closes [#112](https://github.com/shelltime/cli/issues/112)

## [0.1.28](https://github.com/shelltime/cli/compare/v0.1.27...v0.1.28) (2025-10-01)


### Features

* **daemon:** move macOS daemon install from root to user permissions ([b9d7625](https://github.com/shelltime/cli/commit/b9d7625383eba600e9cb3d778091458dfe88651b))
* **daemon:** move macOS daemon install from root to user permissions ([dc759c8](https://github.com/shelltime/cli/commit/dc759c82a2d4b811a6a2e2033ad1d615018621a6))


### Bug Fixes

* **daemon:** remove unused import and fix formatting in uninstall command ([a0279d9](https://github.com/shelltime/cli/commit/a0279d9a42dcdc5e19ec3b620ba0897fe43f09a1))


### Miscellaneous Chores

* release 0.1.28 ([552f43a](https://github.com/shelltime/cli/commit/552f43ab4d174f48edbc1324abf8234a5b949f85))

## [0.1.27](https://github.com/shelltime/cli/compare/v0.1.26...v0.1.27) (2025-09-28)


### ⚠ BREAKING CHANGES

* **model:** Renamed SendHTTPRequest to SendHTTPRequestJSON to reflect the change in default serialization format from msgpack to JSON. This affects all API calls using the HTTP request function.

### Features

* **model:** change default HTTP send method from msgpack to JSON ([1a09822](https://github.com/shelltime/cli/commit/1a098222ba93a8194459e2d8a4cc95d18ac87975))


### Bug Fixes

* **model:** update api tests to use JSON instead of msgpack ([eca15ab](https://github.com/shelltime/cli/commit/eca15abbc4ef658afda388116f8d3a7e686490b7))
* **test:** update tests to use JSON instead of msgpack ([8bb6ad0](https://github.com/shelltime/cli/commit/8bb6ad0703dc1e9f4c58678e6e156cd195466e33))


### Miscellaneous Chores

* release 0.1.27 ([125465f](https://github.com/shelltime/cli/commit/125465f0a6249004851945846428948c0df97807))

## [0.1.26](https://github.com/shelltime/cli/compare/v0.1.25...v0.1.26) (2025-09-27)


### Features

* add daemon reinstall command ([720f195](https://github.com/shelltime/cli/commit/720f1957ca1e1b497ae7fb9ffb55de25c0f13241)), closes [#97](https://github.com/shelltime/cli/issues/97)
* **api:** add SendHTTPRequestJSON and refactor GraphQL to use it ([773aaaf](https://github.com/shelltime/cli/commit/773aaaf5ca3ce4cdfa0236ba12e3b162d10a6b8b))
* **ccusage:** add CCUsage collection service for usage tracking ([d930d8e](https://github.com/shelltime/cli/commit/d930d8e04b4be39a4cece7627ff854b166946681))
* **ccusage:** add CCUsage collection service for usage tracking ([9e9bf18](https://github.com/shelltime/cli/commit/9e9bf181791e57e7110f4a345bc88e1bcf084cb6))
* **ccusage:** add incremental sync support with since parameter ([3a86e36](https://github.com/shelltime/cli/commit/3a86e36a78879b837faf54dfe2d92f8695ce08f1))
* **config:** add exclude patterns to filter commands from server sync ([d8e79e7](https://github.com/shelltime/cli/commit/d8e79e7bed25629c88086505d4257a2da1a1121e))
* **dotfile:** add advanced merge support for config files ([eaf7ea2](https://github.com/shelltime/cli/commit/eaf7ea2ec7e2b02e8d9d73becd00a2df8a020e83))
* **dotfile:** add advanced merge support for Ghostty config files ([f32fd42](https://github.com/shelltime/cli/commit/f32fd4219ca4df6ffbcf01c5b5449811e89bbe57))
* **dotfile:** add support for ignoring sections in collected files ([a8332ee](https://github.com/shelltime/cli/commit/a8332ee086426a7fdf2e4417217d1964c9ac7ad9))
* **dotfile:** add support for ignoring sections in collected files ([2d7b9af](https://github.com/shelltime/cli/commit/2d7b9af6c9d94d3cdd16fd3fe6237632a2129c20))


### Bug Fixes

* **ccusage:** handle timestamp format from GraphQL API ([821150e](https://github.com/shelltime/cli/commit/821150ef2ad2a3ecd67ea8ba3678b9d52205b0c7))
* **ccusage:** improve debug log formatting for timestamps ([13015d8](https://github.com/shelltime/cli/commit/13015d839bd5fa7bb0161c9eae9b6e3c6991902d))
* **ccusage:** update GraphQL query to use correct schema and filter by hostname ([5017fe4](https://github.com/shelltime/cli/commit/5017fe4f1a04d49347218be81ac79a41b630d2d7))


### Miscellaneous Chores

* release 0.1.26 ([2d3ca5e](https://github.com/shelltime/cli/commit/2d3ca5e1e67228970f52ebe0fc0dd46f675f6d9a))

## [0.1.25](https://github.com/shelltime/cli/compare/v0.1.24...v0.1.25) (2025-09-06)


### Features

* **dotfiles:** add dry-run mode and experimental diff merge service ([3a35d1d](https://github.com/shelltime/cli/commit/3a35d1db1c5a3415eb8d5077fbab8f8e2e7d6c03))
* **dotfiles:** add pterm for beautiful pull command output ([c696d5f](https://github.com/shelltime/cli/commit/c696d5fb5ed78df3034c5d49760c77f1c808995c))
* **dotfiles:** enhance pull command with detailed per-app file status tracking ([dd47cc9](https://github.com/shelltime/cli/commit/dd47cc996bc5b111201b19ba80531e48d2457fea))
* **dotfiles:** enhance pull command with detailed per-app file status tracking ([926b4a3](https://github.com/shelltime/cli/commit/926b4a3610416ce14c93f0aaf1ad796cdb3c831e))
* improve dotfiles pull file-saving with go-diff ([480a872](https://github.com/shelltime/cli/commit/480a872a38ace9d05fad5205988e8ae8a1744f24))
* improve dotfiles pull file-saving with go-diff ([49472ee](https://github.com/shelltime/cli/commit/49472ee8f599d290545b97b058d1b5083779c241))


### Bug Fixes

* **model:** improve diff trim to remove additional control characters ([63ebf68](https://github.com/shelltime/cli/commit/63ebf686dd7f820c09c1fed73f54929639df0caa))
* **model:** split ApplyDiff into GetChanges and ApplyDiff methods ([e3f9ecf](https://github.com/shelltime/cli/commit/e3f9ecfafa4d7fd2024a10d40fac672131715d54))
* **model:** update dotfile_apps to use new DiffMergeService API ([5f69531](https://github.com/shelltime/cli/commit/5f695313e4098d8446ae1f1eb5ed654cc532c29b))
* use merged content from go-diff patches instead of just newContent ([aab6b9b](https://github.com/shelltime/cli/commit/aab6b9b6a283318f533498bf9e3f989110d2e62e))


### Miscellaneous Chores

* release 0.1.25 ([5fae10e](https://github.com/shelltime/cli/commit/5fae10e2dfda6cd20a9317015cf6227c3106a4e1))

## [0.1.24](https://github.com/shelltime/cli/compare/v0.1.23...v0.1.24) (2025-09-03)


### Features

* add npm, ssh, kitty, and kubernetes dotfile support ([32c39a2](https://github.com/shelltime/cli/commit/32c39a2023631b307145fd8f63b16038b095051c))
* add npm, ssh, kitty, and kubernetes dotfile support ([3bc5cb0](https://github.com/shelltime/cli/commit/3bc5cb0afb6aa05d4c2cf308a96e817c7f23ed3e))
* add starship config support to dotfiles push/pull ([f7a7d1a](https://github.com/shelltime/cli/commit/f7a7d1a5543acbcae4238c19e720a9c9a9d8ac99))
* add starship config support to dotfiles push/pull ([06e4104](https://github.com/shelltime/cli/commit/06e4104ed19a59782648229ee11d29be04784a1d))


### Miscellaneous Chores

* release 0.1.24 ([83ef433](https://github.com/shelltime/cli/commit/83ef433720e77881a6ff4f5ce12f5832a4126966))

## [0.1.23](https://github.com/shelltime/cli/compare/v0.1.22...v0.1.23) (2025-09-01)


### Features

* add claude configuration support to dotfiles push/pull ([90515c4](https://github.com/shelltime/cli/commit/90515c4343ae00347a0b31b16d4d9344a879cfab))
* add claude configuration support to dotfiles push/pull ([63a67f0](https://github.com/shelltime/cli/commit/63a67f0fc71e85500cc0b79bb82e50e937dbabe5)), closes [#84](https://github.com/shelltime/cli/issues/84)


### Bug Fixes

* **dotfiles:** update Claude config paths to match actual usage ([e738275](https://github.com/shelltime/cli/commit/e73827536b02b389d5005775c417664c0786bc91))


### Miscellaneous Chores

* release 0.1.23 ([124c950](https://github.com/shelltime/cli/commit/124c9502dcd8ffefdf543c413b2851286f69974e))

## [0.1.22](https://github.com/shelltime/cli/compare/v0.1.21...v0.1.22) (2025-08-31)


### Features

* **cli:** add dotfiles command for managing configuration files ([d64d828](https://github.com/shelltime/cli/commit/d64d82856b16c2c85ebcc7e58c06ed4244af6da6))
* **cli:** add dotfiles command for managing configuration files ([4926495](https://github.com/shelltime/cli/commit/49264955f8e33be4394a391e09a183e2ef328d3c))
* **config:** support local config file override ([8613ffd](https://github.com/shelltime/cli/commit/8613ffd5d0014e4d5193b038b68b1ba65bd80439))
* **dotfiles:** add pull command to sync dotfiles from server ([ba17256](https://github.com/shelltime/cli/commit/ba172563144d295fc6fcc538c63c912816ceca03))


### Bug Fixes

* **dotfiles:** update GraphQL endpoint path for dotfiles API ([aa7084e](https://github.com/shelltime/cli/commit/aa7084e275166f94e06ec87f8706e3ad070f879e))


### Miscellaneous Chores

* release 0.1.22 ([32e7cd2](https://github.com/shelltime/cli/commit/32e7cd25a4295196b076afcf369893f678355475))

## [0.1.21](https://github.com/shelltime/cli/compare/v0.1.20...v0.1.21) (2025-07-25)


### Bug Fixes

* **cli:** update copyright year to 2025 ([f7648e4](https://github.com/shelltime/cli/commit/f7648e4ec877c3a35c1b6021d572d76f2ff3c0ce))

## [0.1.20](https://github.com/shelltime/cli/compare/v0.1.19...v0.1.20) (2025-07-25)


### Bug Fixes

* **gitignore:** add promptpal binary to gitignore ([bca12eb](https://github.com/shelltime/cli/commit/bca12ebc536ee6fb6d9698a910e650afad66b6cc))

## [0.1.19](https://github.com/shelltime/cli/compare/v0.1.18...v0.1.19) (2025-07-25)


### Features

* add AI query feature support ([cbd6751](https://github.com/shelltime/cli/commit/cbd67516ca5922c125775e78bbf63fa8d625ec53))
* add msgpack encode/decode module ([fa1c8bb](https://github.com/shelltime/cli/commit/fa1c8bb53b196cc7ffffd5a2254dce30c270d0f7))
* add query command with AI integration ([a84869a](https://github.com/shelltime/cli/commit/a84869a770a9d03e38653fc78ced057c0cae41ac))
* **ai:** add AI auto-run configuration and command classification ([8787fbb](https://github.com/shelltime/cli/commit/8787fbbd203dd37db0ba405803e1f5eb6504eec1))
* **ai:** add PromptPal CI/CD integration ([96a9bda](https://github.com/shelltime/cli/commit/96a9bda9cf6b3bb09308b164db5f96e9e68ba339))
* **ai:** use user token from config file for AI service ([eb7fc7b](https://github.com/shelltime/cli/commit/eb7fc7ba47914df069c62266a582dbdc74f2c37c))
* **daemon:** add PromptPal configuration variables ([7647827](https://github.com/shelltime/cli/commit/7647827f5a604d419874baf0f065a8d7f89a3d57))


### Bug Fixes

* **ci:** use production PromptPal token in release workflow ([18f2f94](https://github.com/shelltime/cli/commit/18f2f949b5d7018480a45a2231f7e52c508e6ad2))
* **config:** remove extra quotes from PromptPal token configuration ([aed01ec](https://github.com/shelltime/cli/commit/aed01ec4d857a6bf7ccd183593ea5ed58ee482d7))
* remove .windsurfrules file ([350a1ab](https://github.com/shelltime/cli/commit/350a1ab18097234071fc111697857accd9e4a3b1))


### Miscellaneous Chores

* release 0.1.19 ([034b856](https://github.com/shelltime/cli/commit/034b85679507f58b2cc6311521bafc7c98b2c7ae))

## [0.1.18](https://github.com/shelltime/cli/compare/v0.1.17...v0.1.18) (2025-06-30)


### Bug Fixes

* **docs:** add CLAUDE.md for AI-assisted development ([6eb7de4](https://github.com/shelltime/cli/commit/6eb7de4394c6fade0b5f3eacc3d6645d336fc79c))
* update release workflow and go.mod dependencies ([6d44100](https://github.com/shelltime/cli/commit/6d44100a5a5418136fc11774440465907185b0a2))
* update test files and configuration ([d3ef2be](https://github.com/shelltime/cli/commit/d3ef2be78e59b2e342f9b8ce9d9b861f4bd636c3))

## [0.1.17](https://github.com/shelltime/cli/compare/v0.1.16...v0.1.17) (2025-05-31)


### Features

* **bash:** add bash shell hook support with install/uninstall functionality ([2af5d5f](https://github.com/shelltime/cli/commit/2af5d5fff6f2c15f2dc4131725c3903fd61b45c5))
* **bash:** add hook file existence check before bash shell installation ([8a33f80](https://github.com/shelltime/cli/commit/8a33f80fef40a0e3891601499e54019db69f5d86))
* **cli:** add doctor command and shell hook installation functionality ([504720b](https://github.com/shelltime/cli/commit/504720b421d5909198f80c6f9a4b69723de8f4e3))


### Bug Fixes

* **doctor:** add daemon service check and improve path handling with base folder validation ([6ca63c5](https://github.com/shelltime/cli/commit/6ca63c541aa8ee7e8dba6bf24262d7ebebb84397))
* **install:** add bin folder check and GitHub issues permission for release workflow ([16feced](https://github.com/shelltime/cli/commit/16fecedb4cf2f0f2afe86228df650958d6407d10))


### Miscellaneous Chores

* release 0.1.17 ([a581bc7](https://github.com/shelltime/cli/commit/a581bc7aa087f9ad4442bddfa0a48d2abedc8437))

## [0.1.16](https://github.com/shelltime/cli/compare/v0.1.15...v0.1.16) (2025-03-04)


### Bug Fixes

* **ci:** rebrand to shelltime ([cbf61eb](https://github.com/shelltime/cli/commit/cbf61ebbeb7ec6ad98a9aa467c69bd1b5c20de39))

## [0.1.15](https://github.com/shelltime/cli/compare/v0.1.14...v0.1.15) (2025-03-04)


### Features

* **alias:** add alias import cli ([3a02c33](https://github.com/shelltime/cli/commit/3a02c33c41a9801be785341f91d1287bacd9f4cd))


### Bug Fixes

* **alias:** add alias import command ([114ec91](https://github.com/shelltime/cli/commit/114ec9120950e36a1d73e469c36eabf296c38f4c))


### Miscellaneous Chores

* release 0.1.15 ([4c74f13](https://github.com/shelltime/cli/commit/4c74f134b84b7d009894fcc548623b4ff1c5822c))

## [0.1.14](https://github.com/malamtime/cli/compare/v0.1.13...v0.1.14) (2025-01-24)


### Bug Fixes

* **daemon:** nack if message not handled ([183a226](https://github.com/malamtime/cli/commit/183a226db2fbfa5ee6dc46bafa4acaebdb493b4d))

## [0.1.13](https://github.com/malamtime/cli/compare/v0.1.12...v0.1.13) (2025-01-24)


### Bug Fixes

* **daemon:** do not return if handle error ([6ae2979](https://github.com/malamtime/cli/commit/6ae29790124f452fe0e602a3f384f105c3a6c8f6))
* **docs:** add encryption on readme.md ([e89d595](https://github.com/malamtime/cli/commit/e89d5959541fd0b2b885124b4430a01ebe5a51ce))

## [0.1.12](https://github.com/malamtime/cli/compare/v0.1.11...v0.1.12) (2025-01-20)


### Features

* **daemon:** add encryption tests on daemon service ([18520ed](https://github.com/malamtime/cli/commit/18520ed6f6fc42c62d5fd00ac6c59217f3191ed1))
* **track:** add encrypt mode ([9135d80](https://github.com/malamtime/cli/commit/9135d807642cb73deafd421e45cd496a4d96fc20))


### Bug Fixes

* **command:** add source field whcih is daemon or cli ([0b645ba](https://github.com/malamtime/cli/commit/0b645ba0cb1c256ff3eb3c63205315bc009a1507))


### Miscellaneous Chores

* release 0.1.12 ([2c93aad](https://github.com/malamtime/cli/commit/2c93aad1f861d9cb63c396118909ebfcf87f2e3c))

## [0.1.11](https://github.com/malamtime/cli/compare/v0.1.10...v0.1.11) (2025-01-12)


### Bug Fixes

* add uninstall daemon service ([594c1b9](https://github.com/malamtime/cli/commit/594c1b9794c66cb14cd087aff1e353b06b3a0d46))
* **doc:** add daemon section ([29aa98c](https://github.com/malamtime/cli/commit/29aa98c620ee84b1d64e7aac8577fc02444b64d9))
* **docs:** add info about daemon service ([53dc12f](https://github.com/malamtime/cli/commit/53dc12f7f83f273b1f52ab9fb08ba10ff1d440d7))

## [0.1.10](https://github.com/malamtime/cli/compare/v0.1.9...v0.1.10) (2025-01-04)


### Bug Fixes

* **cli:** add `ls` for read local data ([a96650c](https://github.com/malamtime/cli/commit/a96650c530c07ddf90ea03e169b4a0e6ecb1aa7b))
* **cli:** add `web` command for open web portal in cli ([7724634](https://github.com/malamtime/cli/commit/7724634995dacba5f6ba49997e0accf5061472f8))
* **cli:** fix daemon help info ([68e0c82](https://github.com/malamtime/cli/commit/68e0c82c7e62cf9e41067c1fb1b477d55af9c333))
* **hooks:** add hooks uninstall method ([499a997](https://github.com/malamtime/cli/commit/499a99725ed5d1fb2e7bc8baa265f01fbb8af01a))
* **ls:** add more warning message for `ls` command ([8a95484](https://github.com/malamtime/cli/commit/8a95484c4577bf84d236d105097df11da3b47309))
* **track:** support nano time in command ([adaa15a](https://github.com/malamtime/cli/commit/adaa15a41d0d8c5cde8ebb076bb7d40ac68a5f77))

## [0.1.9](https://github.com/malamtime/cli/compare/v0.1.8...v0.1.9) (2025-01-01)


### Bug Fixes

* **daemon:** fix symbol link detech on looking username in folder ([528875a](https://github.com/malamtime/cli/commit/528875a0ebe234f1f5b8428d2cddddf70fa21f36))

## [0.1.8](https://github.com/malamtime/cli/compare/v0.1.7...v0.1.8) (2024-12-30)


### Bug Fixes

* **daemon:** fix version ([106234c](https://github.com/malamtime/cli/commit/106234c3204b9a90eae30f6dc5e063946bbcdc9c))
* **daemon:** use root to run daemon service in linux ([c49bfcf](https://github.com/malamtime/cli/commit/c49bfcfaaec169a0429758b1b9d83b58e93c3be2))

## [0.1.7](https://github.com/malamtime/cli/compare/v0.1.6...v0.1.7) (2024-12-29)


### Bug Fixes

* **daemon:** change the socket permission to 777 ([08a1833](https://github.com/malamtime/cli/commit/08a18334af12b4ba4078e2625d025a1e30f94319))
* **daemon:** fix default daemon config issue ([ec5dd76](https://github.com/malamtime/cli/commit/ec5dd769ead47020122d67a2b4280bf31e602123))

## [0.1.6](https://github.com/malamtime/cli/compare/v0.1.5...v0.1.6) (2024-12-29)


### Bug Fixes

* **daemon:** fix plist in daemon ([de83453](https://github.com/malamtime/cli/commit/de834537f91c67b989e4f6c843c92400352a998f))

## [0.1.5](https://github.com/malamtime/cli/compare/v0.1.4...v0.1.5) (2024-12-29)


### Bug Fixes

* **daemon:** install the daemon service in user level ([2507c34](https://github.com/malamtime/cli/commit/2507c34487e9360e6454346262517c1ac5dd53aa))

## [0.1.4](https://github.com/malamtime/cli/compare/v0.1.3...v0.1.4) (2024-12-29)


### Bug Fixes

* **cli:** fix command level of daemon install in cli ([aabc9eb](https://github.com/malamtime/cli/commit/aabc9eb6b721de339e15f9fa7b1140aa0e99e72d))
* **daemon:** change the permission on socket created ([a02c863](https://github.com/malamtime/cli/commit/a02c863e05074adbf9e3094af8f5cef4f9a3ba48))

## [0.1.3](https://github.com/malamtime/cli/compare/v0.1.2...v0.1.3) (2024-12-29)


### Bug Fixes

* **ci:** fix ci to allow multiple binary to archive ([40dd798](https://github.com/malamtime/cli/commit/40dd798bcc0ebd63d23bd38a97ee35e5bd9cd5eb))

## [0.1.2](https://github.com/malamtime/cli/compare/v0.1.1...v0.1.2) (2024-12-29)


### Bug Fixes

* **ci:** move the daemon into a single pack ([5146452](https://github.com/malamtime/cli/commit/51464529d89116888a50c7f056739f1252439699))

## [0.1.1](https://github.com/malamtime/cli/compare/v0.1.0...v0.1.1) (2024-12-29)


### Bug Fixes

* **daemon:** add otel ([4d1c167](https://github.com/malamtime/cli/commit/4d1c167e7ec903eee62a41cf4ddb5c8bf4e33fbc))

## [0.1.0](https://github.com/malamtime/cli/compare/v0.0.49...v0.1.0) (2024-12-29)


### ⚠ BREAKING CHANGES

* daemon process arrived!

### Features

* add daemon service for no wait synchronization ([854384c](https://github.com/malamtime/cli/commit/854384c631c85c440d7342d1c9d0ed7fcaa1a143))
* **cli:** add uninstall command for daemon service ([7166543](https://github.com/malamtime/cli/commit/7166543f9bb495e3b474901269c6d447ef8aa42d))
* **cli:** send to socket if the socket is ready. send to http if not ([9d294c8](https://github.com/malamtime/cli/commit/9d294c826a5db3f0ef8d841ca469c74e9882bba8))
* **daemon:** add basic socket and event handler for daemon ([c82aba3](https://github.com/malamtime/cli/commit/c82aba3396836ef8fc92cdcc2eb397aff1614e14))
* **daemon:** add tests for daemon call ([fa4374c](https://github.com/malamtime/cli/commit/fa4374ce9b4450a8da0bedbb5ab720b96526b017))


### Bug Fixes

* **cli:** add daemon install command ([24ec1bc](https://github.com/malamtime/cli/commit/24ec1bc6565037c10645dc40801383ebad7acd87))
* **cli:** add dry-run flag on sync ([7aaebe9](https://github.com/malamtime/cli/commit/7aaebe984a4695a15c5c23ca8d61473bb33dcfe0))
* **cli:** finish daemon installation basiclly ([f9a26c6](https://github.com/malamtime/cli/commit/f9a26c6497c6081f530bcbba43a07e3b0963503a))
* **cli:** update daemon install cmd register ([2b18297](https://github.com/malamtime/cli/commit/2b182975a2dfed5b30ecec21fe2a588ecbbf673d))
* **daemon:** add daemon service checking and syncing methods ([3638ec6](https://github.com/malamtime/cli/commit/3638ec6c31ec0a24a52d55dfab79435215f8b104))
* **daemon:** add pubsub close on process end ([f1ef90b](https://github.com/malamtime/cli/commit/f1ef90b8dfcd62777049adf8bffa56ffc8a2f695))
* **daemon:** fix daemon parser ([45550bc](https://github.com/malamtime/cli/commit/45550bc78e4ad3e07037db719d30ad63696cdb69))
* **daemon:** fix daemon test file ([b5c8a5d](https://github.com/malamtime/cli/commit/b5c8a5d70f79249021c374318cb2e750ea274f6b))
* **daemon:** fix daemon tests ([35e2d72](https://github.com/malamtime/cli/commit/35e2d72006f71af362769f6816ae723dc0ead0bb))
* **daemon:** fix test file ([70f1c15](https://github.com/malamtime/cli/commit/70f1c1550f3ed0bc950b3516eb2d94ce17a079f4))
* **daemon:** fix test files for daemon ([0472175](https://github.com/malamtime/cli/commit/04721756867385635267a6c5f1de56af3566e074))
* **daemon:** update daemon client ([f3e07f6](https://github.com/malamtime/cli/commit/f3e07f68f0e35aa64213069bae4d44d38ce383f4))
* **handshake:** fix testcase for handshake ([f30ac51](https://github.com/malamtime/cli/commit/f30ac51bd86ca8df35cdf16dfb86608c188341d4))
* **track:** add log for backend is working ([67705b1](https://github.com/malamtime/cli/commit/67705b10f9f6e3afc1967a7706876bd4f1d793c2))


### Miscellaneous Chores

* release 0.1.0 ([80304fe](https://github.com/malamtime/cli/commit/80304fecf0e69c3f6de3eb41c789057fdcdc0407))

## [0.0.49](https://github.com/malamtime/cli/compare/v0.0.48...v0.0.49) (2024-12-13)


### Bug Fixes

* **track:** trim content before checking ([980f986](https://github.com/malamtime/cli/commit/980f98665bba71c48298f51e7b7103d84949633c))

## [0.0.48](https://github.com/malamtime/cli/compare/v0.0.47...v0.0.48) (2024-12-13)


### Bug Fixes

* **docs:** add performance explaination ([a467327](https://github.com/malamtime/cli/commit/a46732786e0f522f0cf08fd8ef17475040cc57c9))
* **docs:** fix config field in readme ([70ebee0](https://github.com/malamtime/cli/commit/70ebee03c944ce25533732ff94d97db963746c9c))
* **docs:** fix docs ([5473019](https://github.com/malamtime/cli/commit/547301994db88fb4f9a5a6c324d905698c019abc))
* **track:** increase the buffer length when parse file line by line ([6145772](https://github.com/malamtime/cli/commit/6145772df0fbf46cb317f8710d9f005630dc1b1c))

## [0.0.47](https://github.com/malamtime/cli/compare/v0.0.46...v0.0.47) (2024-12-13)


### Bug Fixes

* **sync:** make the sync could be force in `sync` command ([025ab3a](https://github.com/malamtime/cli/commit/025ab3a221c576f2ae8822d0211690d58ce6df7d))

## [0.0.46](https://github.com/malamtime/cli/compare/v0.0.45...v0.0.46) (2024-12-13)


### Features

* **sync:** add docs about `sync` command ([826f316](https://github.com/malamtime/cli/commit/826f31668dfc7140def0be123593d863964b3f36))
* **sync:** add sync command ([2236979](https://github.com/malamtime/cli/commit/2236979b0bbbc82a4a044db801e79a9307339a5e))


### Bug Fixes

* **docs:** remove unused docs ([a3e77fc](https://github.com/malamtime/cli/commit/a3e77fc2de237421a8cdc7571814b697c815e6c4))


### Miscellaneous Chores

* release 0.0.46 ([cc44364](https://github.com/malamtime/cli/commit/cc443646677dc7856a4b51c7a85e124de2a52d3c))

## [0.0.45](https://github.com/malamtime/cli/compare/v0.0.44...v0.0.45) (2024-12-13)


### Bug Fixes

* **docs:** update readme ([8c0f281](https://github.com/malamtime/cli/commit/8c0f281784c23afe273ed886ad9028e4d3bee48d))
* **gc:** remove unused empty line on gc ([eea8312](https://github.com/malamtime/cli/commit/eea8312943f629705ac50402ddbe463470c7ce64))


### Performance Improvements

* **model:** `GetPreCommandsTree` performance improve and add benchmark tests ([a0f8ae8](https://github.com/malamtime/cli/commit/a0f8ae8f6f4fb743e179c44b0eefc315063e6609))
* **model:** improve performance on `GetPreCommands` ([8d83ce2](https://github.com/malamtime/cli/commit/8d83ce26344f5645d1022722c37806ef3195e8b3))
* **model:** use bytes operators on postFile to improve performance ([6d15ca0](https://github.com/malamtime/cli/commit/6d15ca0d2794381cccb9f6625c1951cca64fe48d))

## [0.0.44](https://github.com/malamtime/cli/compare/v0.0.43...v0.0.44) (2024-12-13)


### Bug Fixes

* **ci:** ignore codecov generated files ([2109547](https://github.com/malamtime/cli/commit/21095477f36dcd357ad2548031e290ed92158f56))

## [0.0.43](https://github.com/malamtime/cli/compare/v0.0.42...v0.0.43) (2024-12-13)


### Bug Fixes

* **ci:** add uptrace on ci ([cac2a2e](https://github.com/malamtime/cli/commit/cac2a2e3a3cde61cad7497af89fa713ef8c77d38))
* **ci:** set timeout as 3m ([91ca363](https://github.com/malamtime/cli/commit/91ca3634747d6069f5a4a4f9488c7e319cc6fc89))
* **ci:** upgrade codecov action to v5 ([d02c5d6](https://github.com/malamtime/cli/commit/d02c5d6b260ecad2e66def25886e8ccc703d040b))
* **track:** fix mock config service ([bb944f9](https://github.com/malamtime/cli/commit/bb944f9396245d3976c76970708b1800dcc3c290))

## [0.0.42](https://github.com/malamtime/cli/compare/v0.0.41...v0.0.42) (2024-12-13)


### Features

* **trace:** add trace for cli ([bea74de](https://github.com/malamtime/cli/commit/bea74de6f45b3064eba5d1b163edb1cf7c159d62))


### Bug Fixes

* **docs:** update readme ([8bf7e8f](https://github.com/malamtime/cli/commit/8bf7e8fde4dba2578073701b03b351ef569cf309))


### Miscellaneous Chores

* release 0.0.42 ([5c56570](https://github.com/malamtime/cli/commit/5c56570dbc6e455bbec759130983cce373887016))

## [0.0.41](https://github.com/malamtime/cli/compare/v0.0.40...v0.0.41) (2024-12-10)


### Bug Fixes

* **docs:** add shelltime badge ([98e4529](https://github.com/malamtime/cli/commit/98e45296f07b7ab53cf9a4a7a479542750bfa757))

## [0.0.40](https://github.com/malamtime/cli/compare/v0.0.39...v0.0.40) (2024-12-10)


### Performance Improvements

* **api:** reduce tracking data size for performance improve ([c73c17a](https://github.com/malamtime/cli/commit/c73c17ab24f7f95da56576722f586e11d6fd43c4))

## [0.0.39](https://github.com/malamtime/cli/compare/v0.0.38...v0.0.39) (2024-12-09)


### Bug Fixes

* **handshake:** fix check method of handshake ([fd1af55](https://github.com/malamtime/cli/commit/fd1af55f433b0a93c7cfb5df169d58227ec2639d))

## [0.0.38](https://github.com/malamtime/cli/compare/v0.0.37...v0.0.38) (2024-12-09)


### Features

* **handshake:** add handshake support for smooth auth ([c9d8338](https://github.com/malamtime/cli/commit/c9d833819f0b5d26bdf7f0be30ebc90cb703b3f8))


### Bug Fixes

* **version:** remove legacy version info ([31d0c59](https://github.com/malamtime/cli/commit/31d0c5971c0d2e26a680c1f544080f29e6dfe487))


### Miscellaneous Chores

* release 0.0.38 ([412fdc5](https://github.com/malamtime/cli/commit/412fdc50cc56faa21859ae263c61fdc41634f6cd))

## [0.0.37](https://github.com/malamtime/cli/compare/v0.0.36...v0.0.37) (2024-12-07)


### Bug Fixes

* **api:** add testcase for model/api ([925ced5](https://github.com/malamtime/cli/commit/925ced5ad031d13bae467c7714b686cf48852a0d))
* **http:** add timeout on http send req ([4f7880c](https://github.com/malamtime/cli/commit/4f7880ca927f252a0f95e2084ff72e48197006f6))
* **http:** support multiple endpoint for debug ([1251f65](https://github.com/malamtime/cli/commit/1251f65ad95faf582128ac29cc9a4b2d737dde8e))

## [0.0.36](https://github.com/malamtime/cli/compare/v0.0.35...v0.0.36) (2024-12-04)


### Bug Fixes

* **build:** use default ldflags on build ([82cc3ca](https://github.com/malamtime/cli/commit/82cc3ca861aed8da3ffddf3b8d5d4b74a91137fe))

## [0.0.35](https://github.com/malamtime/cli/compare/v0.0.34...v0.0.35) (2024-12-04)


### Bug Fixes

* **ci:** update metadata in main ([28b2bbf](https://github.com/malamtime/cli/commit/28b2bbf8030701eb62f10d6c22cd191f42c52e8d))

## [0.0.34](https://github.com/malamtime/cli/compare/v0.0.33...v0.0.34) (2024-12-01)


### Bug Fixes

* **track:** fix first load tests on track ([0f30741](https://github.com/malamtime/cli/commit/0f3074188a0d8fc6b6bef4b9d25f78251008393e))

## [0.0.33](https://github.com/malamtime/cli/compare/v0.0.32...v0.0.33) (2024-11-24)


### Bug Fixes

* **track:** allow very first command sync to server ([676ece3](https://github.com/malamtime/cli/commit/676ece3340c166d222a43cda496c287846d27d78))

## [0.0.32](https://github.com/malamtime/cli/compare/v0.0.31...v0.0.32) (2024-11-21)


### Features

* **track:** add data masking for sensitive token ([bb2460a](https://github.com/malamtime/cli/commit/bb2460af3e1bc2c55d86f05d0880138d1a2f9e57))


### Bug Fixes

* **os:** correct os info in linux ([c9f5f98](https://github.com/malamtime/cli/commit/c9f5f98bdc38e5b6b01bd8c0246afd9a4f92f2b9))


### Miscellaneous Chores

* release 0.0.32 ([d298613](https://github.com/malamtime/cli/commit/d2986139e434947746811c39a73e7606f83faf8d))

## [0.0.31](https://github.com/malamtime/cli/compare/v0.0.30...v0.0.31) (2024-11-19)


### Bug Fixes

* **gc:** check original file exists before rename it ([3263d47](https://github.com/malamtime/cli/commit/3263d47df98ac91ae69d7e29df4d5e4c373ede71))

## [0.0.30](https://github.com/malamtime/cli/compare/v0.0.29...v0.0.30) (2024-11-16)


### Bug Fixes

* **api:** fix testcase on msgpack decode ([15e9c92](https://github.com/malamtime/cli/commit/15e9c9270eabe8f54bf76d0773ea97e438fd4854))
* **api:** support msgpack in api ([8656c15](https://github.com/malamtime/cli/commit/8656c155a73b96f34899ebb411a29b7bf4881abe))
* **ci:** use release action tag name instead of github ci one ([75fb9bf](https://github.com/malamtime/cli/commit/75fb9bfcb33496bfe36aba079295120c50796712))

## [0.0.29](https://github.com/malamtime/cli/compare/v0.0.28...v0.0.29) (2024-11-16)


### Bug Fixes

* **brand:** fix config folder combination ([7642c97](https://github.com/malamtime/cli/commit/7642c97e0bdfa1108de8408fb2784928016e1153))

## [0.0.28](https://github.com/malamtime/cli/compare/v0.0.27...v0.0.28) (2024-11-16)


### Bug Fixes

* **brand:** rename to shelltime.xyz ([79099e4](https://github.com/malamtime/cli/commit/79099e4a207ae703f58bf52298122163cf07b71e))
* **brand:** rename to shelltime.xyz ([1336fd9](https://github.com/malamtime/cli/commit/1336fd9856ee11a8cc60f6f25535b8043a5553ac))
* **cli:** add version field ([1077519](https://github.com/malamtime/cli/commit/10775191428a76ac2d2c7ac69675dc724e980c15))

## [0.0.27](https://github.com/malamtime/cli/compare/v0.0.26...v0.0.27) (2024-11-16)


### Bug Fixes

* add os and osVersion to tracking data ([68f5f21](https://github.com/malamtime/cli/commit/68f5f214daf20b8a4ca0708633c6935a3ba2f4e9))

## [0.0.26](https://github.com/malamtime/cli/compare/v0.0.25...v0.0.26) (2024-11-10)


### Bug Fixes

* **ci:** add tag to binary ([8b583ed](https://github.com/malamtime/cli/commit/8b583ed08df7754a81707c3c786d37ead17f58e7))

## [0.0.25](https://github.com/malamtime/cli/compare/v0.0.24...v0.0.25) (2024-10-20)


### Bug Fixes

* **track:** fix cursor writer ([fb0cd4d](https://github.com/malamtime/cli/commit/fb0cd4de5ddc1b750e65056bc7175deacfa79449))

## [0.0.24](https://github.com/malamtime/cli/compare/v0.0.23...v0.0.24) (2024-10-19)


### Bug Fixes

* **logger:** close logger only on program close ([187ec6f](https://github.com/malamtime/cli/commit/187ec6ffc007f7bdca92cdf68b40e3fa8064a9eb))

## [0.0.23](https://github.com/malamtime/cli/compare/v0.0.22...v0.0.23) (2024-10-15)


### Bug Fixes

* **db:** ignore empty line on db ([67cdcd5](https://github.com/malamtime/cli/commit/67cdcd5d4ed6b6d381a29e54e2a26e3fff0697c2))
* **db:** use load-once to avoid buffer based parse ([97af089](https://github.com/malamtime/cli/commit/97af0892d0cf634d54daa9888b7be80b78545560))
* **tests:** skip logger settings in testing ([9c9e8ed](https://github.com/malamtime/cli/commit/9c9e8ed7b6af83c5495cac593d70b918157eecd0))

## [0.0.22](https://github.com/malamtime/cli/compare/v0.0.21...v0.0.22) (2024-10-14)


### Bug Fixes

* **db:** fix line parser ([4f01d88](https://github.com/malamtime/cli/commit/4f01d8843035aafee5076f417a45cd615c2e6d8f))
* **log:** enable log on each command ([1374164](https://github.com/malamtime/cli/commit/1374164d736e4fa1e672bc8a57f8fc92be18a841))

## [0.0.21](https://github.com/malamtime/cli/compare/v0.0.20...v0.0.21) (2024-10-13)


### Bug Fixes

* **db:** handle cursor file data not found issue ([6bc2adb](https://github.com/malamtime/cli/commit/6bc2adb9df2eba9e9a91011581957df0c294d0a6))

## [0.0.20](https://github.com/malamtime/cli/compare/v0.0.19...v0.0.20) (2024-10-13)


### Bug Fixes

* **gc:** fix closest node check ([f93a8fb](https://github.com/malamtime/cli/commit/f93a8fb20c73c580f050ed1d207342733ac1ac1a))
* **gc:** fix gc command remove incorrectly unfinished pre commands issue ([2aa7663](https://github.com/malamtime/cli/commit/2aa7663b7c32f38ce615358cd6c17840e75920b4))

## [0.0.19](https://github.com/malamtime/cli/compare/v0.0.18...v0.0.19) (2024-10-13)


### Bug Fixes

* **api:** not parse api response if it's ok ([5d40712](https://github.com/malamtime/cli/commit/5d407126338dd43960726ca31f71cf6e72ef2809))
* **ci:** disable race in testing ([09eaa83](https://github.com/malamtime/cli/commit/09eaa8375c4535eaff3024903f81501f0dcacab7))
* **docs:** add testing badge to readme ([45e8e28](https://github.com/malamtime/cli/commit/45e8e28c3dfd3a085f924b88613d7699073a8a00))
* **gc:** clean pre, post and cursor in gc command ([b56676a](https://github.com/malamtime/cli/commit/b56676a47d8af279901924e4fa8a2378dd290a14))
* **gc:** fix gc command issue and add tests ([9a8ed39](https://github.com/malamtime/cli/commit/9a8ed392cde80e37947535cf258339d1ebb72c23))
* **track:** fix issue that could be sync data more than once ([c822898](https://github.com/malamtime/cli/commit/c8228988092065b5bccfee323b7703a8717f6946))


### Performance Improvements

* **mod:** remove unused mod ([44d2121](https://github.com/malamtime/cli/commit/44d21217c31bb271103b6d17d7dc38c1673f2c74))
* **tracking:** check the pair of pre and post command and sync to server ([3c3a13b](https://github.com/malamtime/cli/commit/3c3a13b894559f502410180d695e775d19d9c77f))
* **track:** use append file to improve performance ([6e361b4](https://github.com/malamtime/cli/commit/6e361b436c1c9389c48ce17d9e6c6531eb85491a))

## [0.0.18](https://github.com/malamtime/cli/compare/v0.0.17...v0.0.18) (2024-10-11)


### Bug Fixes

* **db:** ignore db close error ([0a2c41f](https://github.com/malamtime/cli/commit/0a2c41f11f9d2e4bb9e552afb8c93d6284121d0b))
* **http:** change auth method for http client ([ef398d9](https://github.com/malamtime/cli/commit/ef398d90c756507a7fde26f2f714dca56c7eb25d))

## [0.0.17](https://github.com/malamtime/cli/compare/v0.0.16...v0.0.17) (2024-10-05)


### Bug Fixes

* **log:** ignore panic and put it in log file silently ([7ca505b](https://github.com/malamtime/cli/commit/7ca505bee629da3383fdbcce827409b0c1d20d9a))

## [0.0.16](https://github.com/malamtime/cli/compare/v0.0.15...v0.0.16) (2024-10-05)


### Bug Fixes

* **ci:** fix missing id ([19d5f13](https://github.com/malamtime/cli/commit/19d5f13ef8dfcab7146edf86504e51e53bbaabc8))

## [0.0.15](https://github.com/malamtime/cli/compare/v0.0.14...v0.0.15) (2024-10-05)


### Bug Fixes

* **ci:** enable zip ([5c3464b](https://github.com/malamtime/cli/commit/5c3464b865be3e31e1b8c5cb67ddb2a6c9a7e2ef))

## [0.0.14](https://github.com/malamtime/cli/compare/v0.0.13...v0.0.14) (2024-10-05)


### Bug Fixes

* **ci:** enable sign and nortary ([3a73076](https://github.com/malamtime/cli/commit/3a73076edcc7e3adb3cf508d4b7e69b9711d638a))

## [0.0.13](https://github.com/malamtime/cli/compare/v0.0.12...v0.0.13) (2024-10-05)


### Bug Fixes

* **ci:** fix release config ([da230cf](https://github.com/malamtime/cli/commit/da230cf7aba05bc5b2a6a23c75bd356b21bb73f2))

## [0.0.12](https://github.com/malamtime/cli/compare/v0.0.11...v0.0.12) (2024-10-05)


### Bug Fixes

* **ci:** lock releaser version ([c6e2a21](https://github.com/malamtime/cli/commit/c6e2a21305cf3e3a4022266b03300fd87425a122))

## [0.0.11](https://github.com/malamtime/cli/compare/v0.0.10...v0.0.11) (2024-10-05)


### Features

* **gc:** add gc command ([533044f](https://github.com/malamtime/cli/commit/533044fb10f6eeb4631d670dbca82ca8ae04dc5d))


### Bug Fixes

* **db:** fix db api and log permission issue ([e37dbc4](https://github.com/malamtime/cli/commit/e37dbc456e0c91febd0049c7ed0361aa2e728491))
* **gc:** fix syntax error and update parameters of gc command ([329566e](https://github.com/malamtime/cli/commit/329566ec096d3b37e65f40ca08c7e5ca23a1b9f0))


### Performance Improvements

* **db:** migrate to NutsDB since sqlite is too hard to compile ([f765e7b](https://github.com/malamtime/cli/commit/f765e7bc6500eec805b9e117913984873f8c0a4c))


### Miscellaneous Chores

* release 0.0.11 ([b96d666](https://github.com/malamtime/cli/commit/b96d6663cee287058475d9caed17fb775072368e))

## [0.0.10](https://github.com/malamtime/cli/compare/v0.0.9...v0.0.10) (2024-10-05)


### Bug Fixes

* **ci:** ignore coverage.txt for release ([39b7994](https://github.com/malamtime/cli/commit/39b7994cdb89d68cf87fa075ad43034cec2bd2a4))

## [0.0.9](https://github.com/malamtime/cli/compare/v0.0.8...v0.0.9) (2024-10-05)


### Bug Fixes

* **ci:** use quill for binary sign and nortary ([f885733](https://github.com/malamtime/cli/commit/f8857334545c24f61472ad08da2da94c1b1df0b0))

## [0.0.8](https://github.com/malamtime/cli/compare/v0.0.7...v0.0.8) (2024-10-05)


### Bug Fixes

* **ci:** disable windows build ([e15c7ab](https://github.com/malamtime/cli/commit/e15c7ab33d26c76306a4d85f09f1a948534c0e59))

## [0.0.7](https://github.com/malamtime/cli/compare/v0.0.6...v0.0.7) (2024-10-05)


### Bug Fixes

* **ci:** enable cgo for sqlite ([d3d662e](https://github.com/malamtime/cli/commit/d3d662e26e8b06006ae919ec1979807afa117620))

## [0.0.6](https://github.com/malamtime/cli/compare/v0.0.5...v0.0.6) (2024-10-05)


### Bug Fixes

* **ci:** enable cgo for sqlite ([374e5c3](https://github.com/malamtime/cli/commit/374e5c3da4965b181d51dd1d1408ce2dae6db5ab))

## [0.0.5](https://github.com/malamtime/cli/compare/v0.0.4...v0.0.5) (2024-10-05)


### Performance Improvements

* **track:** save to fs first for performance purpose and sync it later ([57c5606](https://github.com/malamtime/cli/commit/57c56066f92ca22b289ddf233657107b72afdbc0))

## [0.0.4](https://github.com/malamtime/cli/compare/v0.0.3...v0.0.4) (2024-10-04)


### Bug Fixes

* **logger:** add logger for app ([0a9821f](https://github.com/malamtime/cli/commit/0a9821ff2c876f6a0f621df3c15ec28197009ed3))
* **track:** fix track method and logger ([3e52212](https://github.com/malamtime/cli/commit/3e5221280586649bb674ff190743a8412798dbff))

## [0.0.3](https://github.com/malamtime/cli/compare/v0.0.2...v0.0.3) (2024-10-04)


### Bug Fixes

* **track:** add tip on track command ([000a367](https://github.com/malamtime/cli/commit/000a367e73fcfdff566f3eeb2a7e9e5d5242ad18))

## [0.0.2](https://github.com/malamtime/cli/compare/v0.0.1...v0.0.2) (2024-10-04)


### Bug Fixes

* **ci:** fix release command ([1ea4e73](https://github.com/malamtime/cli/commit/1ea4e730c5ab3abe0220be1a208fd295da6d3c2b))

## 0.0.1 (2024-10-04)


### Features

* add track command ([f85660a](https://github.com/malamtime/cli/commit/f85660a63f83c69229fe1d4a4b534a1c76f49b58))
* **app:** add basic command and ci ([976973f](https://github.com/malamtime/cli/commit/976973fde38bd054cbdcff9de26b80b73c855892))


### Bug Fixes

* **ci:** fix ci branch name ([5b08dd8](https://github.com/malamtime/cli/commit/5b08dd85d0d818cd1d7d5686ffeb03303d4b00ae))
* **track:** add more params for track ([24de070](https://github.com/malamtime/cli/commit/24de070375e2acec0aaec479387d50baa42b2561))


### Miscellaneous Chores

* release 0.0.1 ([5517712](https://github.com/malamtime/cli/commit/5517712672634a2d7fb5e1438028b1f3a58beb02))
