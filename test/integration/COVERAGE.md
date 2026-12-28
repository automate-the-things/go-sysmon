# Integration coverage

Which integration test covers each feature of
[docs/SPEC.md](../../docs/SPEC.md), on each transport. How the suites run is in
[Integration tests](../../docs/testing/engineering.md#integration-tests).

## How to read a cell

- **A test name**, `suite: TestName`, is a test in `test/integration/<suite>/`
  that asserts the feature on that transport. A cell names the main tests, not
  every one. A note says what is left out.
- **not covered**: the transport offers the feature and no integration test
  asserts it. Unit tests and the browser and extension suites are not counted.
- **n/a**: the transport does not offer the feature, with the reason.

The columns:

- **CLI**: the `sysmon` commands, `sysmon serve` flags and exit status included.
- **HTTP API**: the routes `sysmon serve` answers, and what it writes to
  Prometheus.
- **Library**: the packages under `pkg/`, called from Go.
- **Desktop binding**: the methods and events of `MonitorBinding`
  ([GUI API](../../docs/gui/api.md)). The harness builds no binary with the
  desktop tags, so no suite runs it.

## Readings

Every snapshot carries these readings, so every transport offers them.

| Feature | CLI | HTTP API | Library | Desktop binding |
|---|---|---|---|---|
| host-info | cli: `TestCLI_Host`, `TestCLI_Host_JSON`; collector: `TestHost_NamesTheDistribution` | server: `TestAPI_SnapshotDescribesThisNode` (hostname only), `TestEvents_AProcessComingAndGoingIsReconstructedExactly` (process list) | not covered | not covered |
| cpu-metrics | cli: `TestCLI_CPU`, `TestCLI_CPU_JSON`; collector: `TestCPU_WhereSysfsIsMasked` | server: `TestAPI_SnapshotDescribesThisNode` (a CPU is listed); cli: `TestCLI_Serve_APIReturnsSnapshot` (core count) | not covered | not covered |
| memory-metrics | cli: `TestCLI_Memory`, `TestCLI_Memory_JSON`; collector: `TestMemory_UnusableSMBIOSTable` | server: `TestAPI_SnapshotDescribesThisNode` (total only) | not covered | not covered |
| disk-metrics | cli: `TestCLI_Storage`, `TestCLI_Storage_JSON` (name and size; SMART health is not asserted) | not covered | not covered | not covered |
| raid-metrics | not covered | not covered | not covered | not covered |
| drive-slot | not covered | not covered | not covered | not covered |
| network-metrics | cli: `TestCLI_Network`, `TestCLI_Network_JSON`; collector: `TestNetwork_SoftwareTopologyIsClassified`, `TestNetwork_AddressesAndResolvers` | not covered | not covered | not covered |
| accelerator-metrics | cli: `TestCLI_GPU`, `TestCLI_GPU_JSON`, `TestCLI_JSONReports` (the reports run), `TestCLI_GPU_ContainsGPUDetails`, `TestCLI_GPU_JSON_Structure` (the GPU sections and fields are present; skipped on a host without a GPU; NPU detail is not asserted) | not covered | not covered | not covered |
| sensor-metrics | not covered | prom: `TestScrape_DescribesTheNodeAndNothingElse` (`/metrics` declares the pressure stall series; its values, temperatures, fans, voltages and power are not asserted) | not covered | not covered |
| virtualization | collector: `TestContainers_EveryRuntimesCgroupLayout`, `TestVMs_ALibvirtGuestIsDescribed`, `TestImages_ReportsTheEnginesInventory`, `TestDetect_InstalledStacksOnAHost`, `TestDetect_NothingInstalled` | collector: `TestServe_InventoryInTheSnapshot`, `TestServe_ListsARunningContainer` | not covered | not covered |

Stand-in peers in the `fleet` and `prom` suites carry RAID, drive, sensor and
GPU readings. Those tests cover the fleet view and the history, not the
collection of the reading, so they are not counted here.

## Service

| Feature | CLI | HTTP API | Library | Desktop binding |
|---|---|---|---|---|
| monitor | config: `TestServe_RefusesANonPositiveInterval` | cli: `TestServer_SetInterval`, `TestServer_GetInterval`; server: `TestAPI_IntervalIsSetAndRefused` | library: `TestMonitor_RefusesAnInvalidInterval`, `TestMonitor_ASlowSubscriberLosesTheOldestReadingNotTheNewest`; server: `TestLifecycle_AMonitorRestartIsNeverShownAsCurrent` | not covered |
| event-stream | n/a: no command reads the stream; the CLI collects locally | server: `TestEvents_SnapshotStream`, `TestEvents_DeltasReconstructTheSnapshotsExactly`; cli: `TestCLI_Serve_EventStream` | server: `TestEmbed_DeltaStreamFeedsAnApplicationDirectly` | not covered |
| tls | server: `TestTLS_UnusableFilesStopTheServiceAtStartup` | server: `TestTLS_ServesHTTPSWithTheOperatorsCertificate` | server: `TestEmbed_TLSPerHandshake`, `TestEmbed_ACallersBaseTLSConfigAndHeaders` | n/a: the window talks to the Go process over Wails, not HTTP |
| tls13-only | n/a: no command selects a version | server: `TestTLS_ServesHTTPSWithTheOperatorsCertificate`; fleet: `TestFlat_EveryPeerFailureIsNamedWithoutItsAddress` | server: `TestEmbed_TLSPerHandshake`, `TestEmbed_AReturningClientShowsItsCertificateAgain`, `TestEmbed_RefusesWhatCannotWork` | n/a: the window talks to the Go process over Wails, not HTTP |
| http-api | cli: `TestCLI_Serve_StartsAndStops`; config: `TestServe_AddressInUseIsAnError` | server: `TestAPI_SummaryAndHistorySnapshotAreWhatAPeerPolls`, `TestAPI_UnknownPathsAndMethods`, `TestHeaders_EveryResponseCarriesTheSecurityHeaders`, `TestProxy_ServesThroughAReverseProxy`, `TestLifecycle_BeforeTheFirstCollection` | server: `TestEmbed_PlainServerMountedOnTheApplicationsRouter`, `TestEmbed_ABareServerSaysWhatItDoesNotHave` | n/a: the window uses bound methods, not HTTP |
| configuration | config: `TestServe_RefusesAConfigItCannotUse`, `TestServe_RefusesABadEnvironmentOverride` | config: `TestSettingsView_NamesTheLayerBehindEverySetting`, `TestSettingsView_WithholdsTopology`, `TestSIGHUP_AppliesTheFileAndNamesWhatNeedsARestart`, `TestWatch_ReloadsAnEditedFile` | library: `TestConfigLoad_FlagOutranksEnvironmentOutranksFile`, `TestConfigReload_BootOnlySettingsAreDeferredNotApplied`, `TestConfigView_WithholdsWhatAnUnauthenticatedReaderMustNotLearn` | n/a: the binding has no settings method |
| alerts | server: `TestAlerts_AThresholdThatCannotBeUsedStopsTheService` | server: `TestAlerts_TheRealHostRaisesAndClearsThem`; prom: `TestCadence_UnchartableHistoryIsRaisedAndRefused` | not covered | n/a: only the HTTP server evaluates alerts |
| fleet | fleet: `TestFlat_BadPeerTLSStopsTheServiceAtStartup` | fleet: `TestFleetTree_ThreeLevelsOfRealProcesses`, `TestFlat_QueriesPagesAndTheRollup`, `TestFlat_ClientCertificateIsRequired`, `TestFlat_EveryPeerFailureIsNamedWithoutItsAddress`, `TestReload_PeersAreAddedRemovedAndRepointedOnSIGHUP` | not covered | n/a: the binding has no fleet method |
| prometheus-metrics | n/a: no command prints metrics or history | prom: `TestScrape_DescribesTheNodeAndNothingElse`, `TestRemoteWrite_PushesTheNodesOwnSamples`, `TestHistory_ReadsBackWhatWasWritten`, `TestAggregator_WritesItsPeersHistory` | library: `TestMetricsWrite_ZFSARCGauges` (the ZFS ARC, kernel available and memory breakdown gauges only) | n/a: the binding has no metrics or history method |

## Clients and interfaces

| Feature | CLI | HTTP API | Library | Desktop binding |
|---|---|---|---|---|
| cli | cli: `TestCLI_TextReports`, `TestCLI_JSONReports`, `TestCLI_RefreshRedrawsUntilInterrupted`; collector: `TestDoctor_ReportsWhatThisHostCanDo`; config: `TestLogging_WritesToTheLogFile`, `TestLogging_LevelsFilter` (`sysmon healthcheck` and the desktop launch are not covered) | n/a: this feature is the command line | n/a: this feature is the command line | n/a: this feature is the command line |
| gui | n/a: the pages are drawn in a window or a browser | server: `TestAssets_TheDashboardIsServedWithCacheValidation` (the files are served; the pages are tested by `make test-e2e`) | not covered | not covered |
| desktop-extensions | n/a: the applet reads the HTTP API | not covered (the applet is tested by `make test-extensions` and `make test-extensions-desktop`) | n/a: the applet is JavaScript and reads the HTTP API | n/a: the tray reads the monitor directly, not the binding |
| wire-types | not covered | server: `TestAPI_SnapshotDescribesThisNode` (no list is null) | not covered | not covered |
| library | n/a: this feature is the Go library | n/a: this feature is the Go library | server: `TestEmbed_PlainServerMountedOnTheApplicationsRouter`, `TestEmbed_RefusesWhatCannotWork` (the builds without cgo and in FIPS mode are checked by `make check-cgo-clean` and `make test-fips`) | n/a: this feature is the Go library |

The TypeScript generator behind `wire-types` is a developer command, not a
transport. tools: `TestTsgen_RegeneratesTheCommittedFilesExactly` and
`TestTsgen_ModelsEveryWireForm` cover it.

## Packaging and deployment

| Feature | CLI | HTTP API | Library | Desktop binding |
|---|---|---|---|---|
| container-image | not covered | not covered | n/a: the image ships a binary | n/a: the image is built without the desktop tags |
| remote-deployment | config: `TestNotify_ReadyPingsAndShutdown`, `TestNotify_APingThatCannotBeDeliveredIsReported`, `TestMemoryLimit_DerivedFromTheWatermark` (`make deploy` is not covered) | n/a: no route installs or manages the service | library: `TestWatchdog_APingReachesTheManagerWhileTheServerAnswers`, `TestWatchdog_NoPingWhileCollectionIsStale` | n/a: the service runs the server binary, not the desktop app |

## Repository features

These describe how the project is built, released and documented. No transport
offers them, so all four columns are n/a for that reason.

| Feature | CLI | HTTP API | Library | Desktop binding | Tests outside the transports |
|---|---|---|---|---|---|
| ci-pipeline | n/a | n/a | n/a | n/a | tools: `TestBuildtags_ThisRepositoryUsesOnlyShippedTags`, `TestTlscheck_ThisRepositoryKeepsToTLS13`, `TestCheckpins_ThisRepositoryAgreesWithItsPins`, `TestChecklatest_ALaggingPinFailsWithItsVerdict`; `make integration-test-ci-pipeline`; `make integration-test-lockfile-registry` |
| release-pipeline | n/a | n/a | n/a | n/a | not covered |
| project-docs | n/a | n/a | n/a | n/a | projectdocs: `TestSpecFeaturesAreWellFormed`, `TestEveryFeatureHasAFolder`, `TestRoadmapAgreesWithSpec`, `TestDocumentsLinkEachOther` |
| docs-match-main | n/a | n/a | n/a | n/a | not covered; review checks that the text matches main |

## Planned features

The SPEC lists `release-signing`, `sbom` and `service-checks` as planned. They
are not built, so every transport is n/a.

| Feature | CLI | HTTP API | Library | Desktop binding |
|---|---|---|---|---|
| release-signing | n/a: planned | n/a: planned | n/a: planned | n/a: planned |
| sbom | n/a: planned | n/a: planned | n/a: planned | n/a: planned |
| service-checks | n/a: planned | n/a: planned | n/a: planned | n/a: planned |
