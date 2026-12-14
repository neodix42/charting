# CryptoDesk

<img src="frontend/src/assets/cryptodesk.svg" width="64" height="64" alt="CryptoDesk diamond logo">

**Live market charts and a visual historical Screener for Ubuntu and Windows.** Follow crypto spot/perpetual markets and JForex forex, metal and CFD quotes, download historical datasets, calculate indicators, and find the bars where your conditions matched—all from one desktop workspace.

[Download](#download) · [Charting features](#charting-features) · [Dukascopy](#dukascopy-charts) · [Screener](#screener) · [Visual filters](#analysis-build-smart-filters-visually) · [Predictions](#predictions) · [Build from source](#build-from-source) · [Full user guide](APP_README.md)

![CryptoDesk light-theme workspace with two BTCUSDT charts, moving averages, volume and MACD](docs/screenshots/chart-workspace.png)

*Independent 1-hour and 4-hour charts with SMA, EMA and resizable MACD panes. All screenshots use the light theme. They show the current UI in explicit documentation demo mode: chart candles were recorded from public Binance data, and Screener calculations use genuine Dukascopy histories. Downloader progress is illustrative. See [screenshot sources](docs/screenshots/README.md).*

- **A workspace that remembers your layout.** Up to 20 chart tabs and 9 charts per tab, with independent instruments, periods, indicators and drawings.
- **Public market data without an account.** Binance, Bybit and Hyperliquid spot/perpetual markets, plus Coinbase spot. Hyperliquid includes dynamically discovered builder (HIP-3) markets and separate live Bid/Ask. No API keys required.
- **Authenticated Dukascopy charts.** JForex forex, metals and CFDs (indices, commodities, stocks, ETFs and crypto) available to your Demo or Live account, with historical Bid candles and realtime quotes through the included bridge.
- **Historical downloads across asset classes.** Browse 1,499 Dukascopy instruments in 39 categories and download multiple symbols in parallel with shared request pacing.
- **Reusable indicator data.** Enrich CSVs with 40 technical indicators plus UTC Weekday and Hour fields; refresh histories and recalculate applied indicators together.
- **Smart visual filters.** Compare prices, indicators, numbers and earlier bars; combine conditions, scan every closed historical bar, inspect matches on a chart, and optionally simulate SL/TP outcomes.
- **Local forecasts.** Use Toto 2.0 with downloaded Close histories, plot the median and estimated 10th–90th percentile band, and retain dated forecast snapshots separately from market data.
- **Local files and persistence.** SQLite workspace saving, export/import, resumable downloads, remembered Screener choices and named condition sets.

## Download

| Platform | Package in the [latest release](https://github.com/neodix42/charting/releases/latest) | Run |
|---|---|---|
| Ubuntu x64, system GTK/WebKit | `cryptodesk-X.Y.Z-linux-amd64.tar.gz` | Extract, then run `./cryptodesk` |
| Windows x64 | `cryptodesk-X.Y.Z-windows-amd64.zip` | Extract the whole ZIP, then run `cryptodesk.exe` |

[All releases](https://github.com/neodix42/charting/releases) · [Latest SHA-256 checksums](https://github.com/neodix42/charting/releases/latest/download/SHA256SUMS)

**Extract the complete archive.** Ubuntu and Windows packages include the private Node runtime, Dukascopy downloader, indicator library and browser support used by Screener. Keep `screener-runtime` alongside the application; no global Node/npm or runtime `npx` installation is needed. See [updating the Screener downloader](#updating-the-screener-downloader) to check, restore or upgrade its pinned dependency.

For Dukascopy charts on **Linux and Windows**, keep the included **`jforex-runtime`** folder beside the executable. Local `./build.sh` outputs carry the matching bridge and can run directly; the optional `./install-user.sh` updates the desktop launcher and its complete installed bundle. Standalone Linux executables without a sibling runtime retain the user-installed bridge fallback under `$HOME/.local/share/cryptodesk-app`, honoring an absolute `XDG_DATA_HOME`. JForex additionally needs **Java 17 or newer** installed separately. Its pinned vendor SDK downloads into the private app profile on the first connection; it is separate from the preinstalled Screener downloader.

The Windows ZIP includes a pinned WebView2 runtime. Keep `WebView2` and `portable.marker` beside the executable in a writable local folder; application data stays in its portable `data` folder. The executable is unsigned; native Windows GUI verification remains pending. See [Windows portable details](docs/WINDOWS_PORTABLE.md) and [installation instructions](APP_README.md#run-the-built-release).

### Linux runtime requirements

The small Linux archive requires **GTK3, WebKitGTK 4.1 and libsoup3 runtime libraries** installed on the system. GTK3 provides the native desktop window; WebKitGTK renders the interface and runs its JavaScript; libsoup3 and GLib networking provide the webview's HTTP/TLS support. The bundled Screener Chromium also uses NSS/NSPR, ALSA and X11 support libraries. Ubuntu's [WebKitGTK package](https://packages.ubuntu.com/noble/amd64/libwebkit2gtk-4.1-0) installs its dependent libraries automatically.

On **Ubuntu Desktop 24.04 or 26.04 x64**, install the runtime dependencies once:

```bash
sudo apt update
sudo apt install -y \
  libgtk-3-0t64 libwebkit2gtk-4.1-0 libsoup-3.0-0 \
  glib-networking gsettings-desktop-schemas dconf-gsettings-backend \
  ca-certificates fonts-dejavu-core \
  libnss3 libnspr4 libasound2t64 libxss1
```

These are runtime packages; Go, a compiler and the `-dev` packages are needed only when building from source. Run CryptoDesk from a graphical desktop session with working graphics drivers. GitHub releases build on Ubuntu 24.04 x64; older systems require separate verification, and local builds inherit their build host's glibc requirement. The Linux archive includes optional `install-user.sh` for application-menu and desktop shortcuts. Linux releases use the system GTK/WebKit libraries; the separate bundled GTK/WebKit archive is retired.

For **JForex charts**, also install a Java runtime:

```bash
sudo apt install -y openjdk-17-jre-headless
```

## Charting features

First launch opens **one tab with one chart**. New tabs also start with one chart; larger grids add empty slots for you to fill. Later launches restore your actual saved workspace.

- **Independent charts:** choose source, instrument and period per chart. Chart intervals are **1m, 5m, 15m, 1h, 4h, 1d and 1w**. Binance USD-M/COIN-M and Bybit linear/inverse perpetuals are supported; Hyperliquid supplies spot and native/builder perpetuals with live Bid/Ask (latest 5,000 native history bars; Monday weeks derived from daily candles); Coinbase supplies spot markets; Dukascopy supplies all instruments available to the connected JForex account, including forex, metals and CFDs.
- **Indicators and drawings:** SMA, EMA, Ichimoku Cloud and MACD, with editable parameters, colors and multiple instances. Adjust moving-average widths and resize MACD panes. Add arrows, horizontal levels and trend lines; select, move or remove drawings.
- **Flexible layouts:** drag tabs/charts, resize grid tracks, maximize a chart, rename tabs and duplicate layouts. Shared period and indicator controls apply to the current tab's charts.
- **Display controls:** Dark, Light, Matrix (black/lime), Cyberpunk and Red Sands themes, global font size, display timezone, candlestick/line rendering, volume, linear/log scales, saved viewports and configurable right-side chart space. **Settings → Appearance → Theme** updates the interface, opened dropdown menus and chart colors immediately and remembers your choice. **Font size** scales interface text and chart labels from **10–24 px** (default **15**).
- **Automatic saving:** SQLite persistence, password-protected ZIP workspace transfer and recovery snapshots (with legacy JSON import). Optional local candle storage reuses genuine downloaded chart history across restarts.
- **Efficient live feeds:** only the active chart tab renders and subscribes. Opening Screener or Predictions saves chart views and releases live chart subscriptions; returning restores the selected tab. Connection and provisional-data states remain visible.

Useful shortcuts: **Ctrl+T** adds a tab, **Ctrl+Shift+N** adds a chart, **Ctrl+Tab / Ctrl+Shift+Tab** switches tabs, and **Ctrl+W** confirms closing the active tab. CryptoDesk displays market data and does not place trades.

Settings are grouped into **Appearance**, **Storage**, **Screener**, **Predictions**, **Dukascopy**, **Hyperliquid**, **FreeCryptoAPI**, **Telegram Bot**, **Export** and **Debug** tabs. Appearance controls theme, text size, timezone and chart spacing; Storage controls the local chart-candle cache; Screener sets the CSV folder; Predictions selects the local model and its storage folder; Dukascopy stores JForex credentials and tests the connection; Hyperliquid stores a dedicated API-agent key and tests its authorization; Telegram Bot stores a masked API token and recipient, with a test notification; Export contains workspace import/export/reset; Debug contains resource and backend diagnostics. Light is the default from the native window and initial loading screen onward, and uses a blue accent; switching themes repaints action buttons, progress bars, candles and volume immediately.

**Portable workspace:** Settings → Export creates a password-protected ZIP with all saved credentials and app/UI preferences. Optionally select **Export downloaded data**; the dialog shows approximate data and ZIP sizes. Import requests the password, validates the archive, and applies it after closing and reopening CryptoDesk. Saved paths are adapted to the receiving computer and existing settings are backed up. Legacy JSON imports remain supported. See the [portable workspace guide](APP_README.md#portable-workspace).

For explicitly confirmed Buy/Sell orders from Hyperliquid or Dukascopy chart menus, see the [chart trading guide](APP_README.md#trading-from-hyperliquid-and-dukascopy-charts). Quantity, protective orders and leverage follow each provider’s supported market/account rules.

In **Settings → Telegram Bot**, enter your masked **Telegram Bot API Token** and **Recipients (comma-separated)**, for example `@alice, @bob, 12345678` (up to 20 usernames/private chat IDs). The app displays the actual bot name when usernames are entered. Each selected user must open it and press **Start**. Click **Test** to save the settings and send one notification per unique chat, with partial-delivery feedback when needed. Only listed recipients receive notifications; other people pressing `/start` are not subscribed. Token, recipient list and individually verified chat IDs persist locally and are included in encrypted workspace ZIP exports; diagnostics exclude the token. Save sends no messages. Start automatic monitoring explicitly in **Screener → Live Alerts**.

<a id="dukascopy-forex-charts"></a>

## Dukascopy charts

1. Install **Java 17+**, and on Linux run the release's `./install-user.sh`. Linux prefers **`/usr/bin/java`**, followed by Java on `PATH`, then `JAVA_HOME/bin/java`; an IDE's `JAVA_HOME` does not replace the system runtime. Windows users can use [Eclipse Temurin 17 x64](https://adoptium.net/temurin/releases/?version=17&os=windows&arch=x64), with Java on `PATH` or `JAVA_HOME` set to its installation folder.
2. Open **Settings → Dukascopy**, select **Demo** or **Live**, enter **JForex Username** and **JForex Password**, then click **Test connection**. First setup downloads about **43 MB** of checksum-pinned SDK dependencies; **Cancel test** stops a pending connection check. Live accounts can use the optional displayed PIN challenge.
3. Select **Dukascopy** in a chart's source dropdown, then choose any available **Forex**, **Metal** or **CFD** instrument. The complete list is discovered from the authenticated account, including its supported currencies, metals, indices, commodities, stocks, ETFs and crypto CFDs.

Charts use **Bid** history and live quotes, with all seven chart periods and UTC candle boundaries. Forex weekends/holidays remain gaps; the status shows quote freshness and market closures. Volume retains the SDK's native values (forex in millions; other assets in provider units), rather than centralized exchange trade volume.

Historical data loads independently of connection controls and live subscriptions. Slow history requests have a 45-second deadline and report a chart error while live quotes remain subscribed. **Close settings** cancels a pending connection/PIN test after saving credentials, so a stalled check does not hold the dialog open.

Credentials stay in the local profile and are included in password-protected workspace ZIP exports; the local password is masked in the UI and stored without application-level encryption. JForex charts automatically save accepted closed candles in a private account/environment-scoped SQLite cache, alongside the SDK cache. Reopening or restarting restores local candles immediately, then appends missing data with a small overlap instead of downloading the full initial history again. Successful query checkpoints preserve weekend gaps and allow interrupted catch-up to resume safely. Older downloaded pages are reused locally too; current partial candles still refresh from the provider. This persistence remains active independently of the optional public-crypto Storage setting. Changing identities preserves each account’s own history, and cache errors remain visible. Screener CSV downloads continue to use dukascopy-node independently. See the [JForex setup, storage and PIN guide](APP_README.md#dukascopy-charts); [STATUS.md](STATUS.md) records automated checks, reported Live connectivity and remaining live/desktop verification.

## Screener

The fixed **Screener** tab sits beside **Predictions**, to the right of the chart tabs. Its four screens form one workflow:

| Screen | What you do | What you get |
|---|---|---|
| **Downloader** | Select symbols, timeframe and dates | Local historical CSV files |
| **Enrichment** | Choose indicators and parameters | New columns in those same CSV files |
| **Analysis** | Build visual conditions and optionally simulate trades | Matching assets, occurrence counts, TP hit rates and match charts |
| **Live Alerts** | Named alerts from reusable conditions on H1/D1/W1 candles and independent market sources | Telegram notifications with asset, condition, UTC time and indicative Entry/SL/TP |

Chart feeds come from Binance, Bybit, Coinbase, Hyperliquid and the authenticated Dukascopy JForex bridge. Screener histories use **dukascopy-node** independently and retain its instrument names, available history and provider-access restrictions. Once downloaded, enrichment and analysis run locally against those files.

### Downloader: choose symbols and collect history

![Light-theme Screener Downloader with grouped instruments, timeframe controls and per-symbol download progress](docs/screenshots/screener-downloader.png)

*Select individual instruments, whole categories or the complete catalog. Each queued symbol has its own status and progress; the progress rows pictured here are examples.*

1. Open **Screener → Downloader**. Search or expand categories such as crypto assets, forex, commodities, indices, stocks, ETFs and bonds.
2. Select the instruments you want—for example, **BTCUSD** and **ETHUSD**.
3. Choose one common timeframe and UTC date range. **From** is inclusive; **To** is exclusive. Available history depends on the instrument.
4. Press **Download**. Up to **5 symbols download in parallel** by default. Additional symbols wait in the queue; progress, completed paths and provider errors appear per symbol.

Set **Settings → Screener → Worker threads** to **1–20**, default **5**. This saved setting controls Downloader, Enrich and **Refresh data and indicators**, including resumed downloads. Finish or cancel active work before changing it. Each download worker fetches one source file at a time. The shared provider queue spaces request starts at least **two seconds apart**, while requests from different workers can overlap after the initial browser-session check. This is CryptoDesk's conservative pacing policy, not a published Dukascopy quota. HTTP **429** pauses the queue using `Retry-After` or exponential backoff. Wait reasons appear in each job's status, and cooldowns survive app restart.

An HTTP **403** is an access refusal, and does not establish that a rate limit was exceeded. CryptoDesk stops requests and records a **15-minute access-denial cooldown**, extended if the provider asks for longer. The error shows when to retry manually; restarting or clicking Resume during the cooldown sends no new request. Existing CSVs and committed checkpoints are retained. If access is still refused after the cooldown, use [Dukascopy support](https://www.dukascopy.bank/contact/); reducing the rate cannot guarantee that a WAF refusal will clear. The upstream library also treats [rate limits separately from browser verification](https://github.com/Leo4815162342/dukascopy-node/blob/master/src/buffer-fetcher/rate-limit.ts).

**Select all downloaded assets** replaces the selection with symbols that already have CSV files in the current Screener folder, across all date ranges and timeframes. Search and collapsed categories do not limit it. Files from earlier sessions count; removed files and unfinished downloads do not.

**Download** maintains **one CSV per symbol and timeframe** and fetches **only missing ranges**. An earlier **From** prepends history; a later **To** appends it. Already covered ranges need no download, and narrowing the selection never removes saved bars. The filename expands to cover the earliest saved/requested start and latest saved/requested end, including actual CSV timestamps. Applied indicators are recalculated over the combined history so earlier data supplies the correct warm-up context.

**To** remains exclusive. Selecting tomorrow UTC downloads the latest available data through the time the batch starts, including a current partial candle. Partial candles may be fetched again until closed. Downloaded ranges and their checkpoints survive restart, including separate earlier/later ranges. Older overlapping or separate files for the same symbol/timeframe are merged into one history; the superseded CSVs are removed from the main folder after safe publication, with exact originals retained in hidden backups. Dukascopy source files can span larger time buckets, but only missing requested rows are merged.

Valid empty source intervals are skipped without creating candles. Later intervals continue downloading; an entirely empty new history reports no data. Updates and refresh retain the saved history and indicators when no newer candles are available.

The Downloads panel shows **10 jobs per page**, with totals for **completed** and **failed** downloads. Its status filter includes **Failed** and **Completed**; **All statuses** includes completed jobs alongside queued, running and other jobs. Filtering happens before pagination.

The pinned [dukascopy-node](https://github.com/Leo4815162342/dukascopy-node) integration supports **1,499 instruments across 39 categories** and ten timeframes: **tick, s1, m1, m5, m15, m30, h1, h4, d1 and mn1**. Choose `d1` for daily indicator research or an intraday interval for hour-based conditions.

Downloads continue when you switch screens. **Closing the app pauses unfinished downloads; the next launch resumes them automatically from committed batches.** Symbol selection, timeframe, dates and category open/closed states are remembered. Resumed queues use the saved Worker threads setting; older profiles without that setting start with 5. Completed files are retained. **Cancel downloads** discards unfinished work and stops automatic continuation; **Resume downloads** can retry failed or paused jobs.

Use **Settings → Screener → Screener download folder** to change the destination. The default on Linux is `~/.local/share/cryptodesk/screener`; Windows portable builds use `data/screener`. Changing the setting does not move previous files. Network/provider failures are reported visibly. If the bundled downloader is unavailable, the screen reports the runtime error and offers **Retry downloader**; restore the complete release archive before retrying.

### Enrichment: turn histories into indicator datasets

![Light-theme Screener Enrichment showing MACD parameters, CSV date ranges, available columns and completed calculations](docs/screenshots/screener-enrichment.png)

*The file list shows each dataset's timeframe, actual UTC timestamps from its first and last rows, and comma-separated fields. MACD adds its line, signal and histogram columns while retaining existing prices and indicators.*

1. Open **Screener → Enrichment** to inspect downloaded files and their available fields. Select **Period**: **All periods** or a downloaded-data timeframe such as **m1**, **m5**, **h1** or **d1**.
2. Choose an indicator, its parameters and, where applicable, a price source.
3. Press **Enrich** to calculate it for CSV files of the **selected period**, including files on other list pages. The button shows the selected file count; other periods remain untouched. Overall and per-file progress show completion or errors.
4. Repeat for the indicators you want to compare in Analysis.

The file list uses **20 rows per page** and continues to show all periods. Enrich processes the selected period across every page; **Refresh data and indicators** continues to refresh all periods. Both use the saved **Worker threads** setting, default **5** parallel files. **Enrich** calculates local indicators without making provider requests. Each **Refresh** worker finishes downloading its asset before recalculating its indicators. Overall and per-file progress show completed, active and queued work.

The bundled [trading-signals](https://github.com/bennycode/trading-signals) integration provides **40 technical indicators** across moving averages, momentum, trend, volatility and volume. Examples include SMA/EMA, RSI, MACD, Ichimoku/Tenkan/Kijun, ATR, Bollinger bands, Donchian channels, stochastic oscillators, ADX, OBV and VWAP.

Readable column names include `sma_200`, `tenkan_9`, `kijun_26`, `rsi_14`, `atr_14`, `macd_signal_12_26_9` and `macd_histogram_12_26_9`. Repeating an indicator replaces its matching columns; other fields remain intact. Initial warm-up values stay empty—for example, a 200-period SMA needs sufficient earlier rows before it can participate in a match.

The **Time** category adds **Weekday** (`weekday`, Monday **1** through Sunday **7**) and **Hour** (`hour`, **0–23**). Both use the original timestamp in **UTC**, take no parameters and need no warm-up. Candle timestamps describe the bar's opening time, so daily files normally have Hour `0`; use intraday data for hour-of-day filters.

The two file actions have different purposes:

| Action | Behavior |
|---|---|
| **Reload file list** | Discover and display files and headers without downloading or recalculating data. |
| **Refresh data and indicators** | Download missing/new history, repair gaps, revise overlapping source values, append fully closed bars, and recalculate every applied indicator using its saved parameters. |

Enrich and Refresh first consolidate legacy files for each symbol/timeframe locally, preserving all saved bars and recalculating the combined indicator columns. Refresh then downloads through the instant you clicked and recalculates indicators over the updated history. A subsequent provider error, including HTTP 403, leaves the consolidated file available. New candles must be fully closed at the shared cutoff; ticks are included up to it. **UTC period** follows the actual most recent CSV row, while the filename expands to the updated date range. Progress and file lists follow the new filename. Market closures and provider availability can leave the last row earlier than the cutoff.

Refresh verifies histories without a trusted coverage fingerprint from their earliest saved/requested start through that cutoff; verified files use recent overlap and new data. History publication keeps a recovery journal and exact originals in `.cryptodesk-history-publications`; individual enrichment backups remain in `.cryptodesk-enrichment-backups`. Unknown derived columns or missing inputs produce per-file errors while preserving originals. Completed changes survive restart; interrupted **enrichment or refresh must be run again**. See the [full enrichment guide](APP_README.md#enrichment) for backup locations, source selection and recovery details.

### Analysis: build smart filters visually

**Visual condition rows** let you express a research rule without writing code. Choose a left value, an operator and a right value. Add rows with **+ Add condition**, remove them with **−**, and combine them with **AND**: every row must hold at the evaluated bar.

Hover an operator control or its **?** help button for its description and an example. The help button also works with keyboard focus, including for comparisons inside temporal rules.

![Light-theme Analysis visual filter builder with two AND conditions and saved condition sets on the right](docs/screenshots/screener-analysis.png)

*Example: Close is above SMA(200), and the MACD histogram crossed above zero within the last three closed bars. Named condition sets are available in the right sidebar.*

Both sides can use:

- **Prices or fields:** Close/Price, Open, High, Low, volume or an enriched indicator already present in the file.
- **Constants:** enter a number such as `0`, `40` or `60`.
- **Earlier bars:** set **Bars ago** to `1` for the preceding closed bar, `2` for two bars earlier, and so on. `0` refers to the latest fully closed bar available at the historical point being checked.
- **Other timeframes:** use **Same as file**, or select an available companion timeframe for the same asset. Download and enrich those companion files first.
- **Window values:** use the optional highest/lowest aggregation to compare against a range of earlier values.

Timeframe alignment uses only bars that had **fully closed** at the point being evaluated. For example, an intraday rule can use the last closed daily indicator without reading the future daily close.

| Operator | Example rule |
|---|---|
| **Is above / Is below** | Close is above SMA(200), or Kijun is below Tenkan. |
| **Is equal** | Weekday is equal to `1` (Monday), or Close is equal to Open. |
| **Crosses above / Crosses below** | Tenkan crosses above Kijun, comparing the preceding and current closed bars. |
| **Is between** | RSI is between `40` and `60`, including both boundaries. |
| **Is within a distance** | Close is within `0.2 × ATR(14)` of SMA(200). |
| **Occurred within** | A MACD histogram cross above `0` occurred within the last `3` closed bars. |
| **Remained true for** | Close remained above SMA(200) for `5` closed bars. |
| **Highest in window / Lowest in window** | Close exceeds the previous `20`-bar High, or falls below the previous `20`-bar Low. The current bar is excluded from the reference window. |

**Is equal** compares numeric values exactly, with no rounding or tolerance. It supports indicators, prices, constants and earlier bars, including inside **Occurred within** and **Remained true for**. Use **Is within a distance** for approximate equality. Missing values and indicator warm-up blanks never match.

**Try the filter shown above:**

1. Download daily BTCUSD and ETHUSD histories with enough bars for SMA(200), then enrich them with **SMA**, period `200`, and **MACD**, fast `12`, slow `26`, signal `9`.
2. In Analysis, set the first row to **Close → Is above → SMA (200)**.
3. Add a second row: **Histogram (12, 26, 9) → Occurred within → Constant 0**. Set **Comparison** to **Crosses above** and **Closed bars** to `3`.
4. Leave both timeframes at **Same as file** and **Bars ago** at `0`, then press **Apply conditions**.

Choose **Period of data**: **All periods**, **d1** or **h1**. This filters the files scanned, independently of the timeframe selected inside a condition operand. The choice is saved with the draft and named conditions.

Below **Apply conditions**, **Asset categories to scan** lists the same categories as Downloader. All categories start enabled. Use individual checkboxes, **Select all** or **Deselect all** to choose the scan scope. Only downloaded files in the selected categories are evaluated; the selection is retained in the draft and saved condition sets.

You can also enrich Weekday/Hour and add rows such as **Weekday is between 1 and 5** or **Hour is between 8 and 16** for UTC calendar filters.

#### Simulate a trade after each match

Click **Simulate trade** beside **Add condition**, select **Trade type: Long or Short** (Long by default), then choose a **Stop Loss** field and a **Duration** from **1–10,000 bars**. Field dropdowns include OHLC and enriched indicator columns. **Bars ago**, next to Stop Loss, defaults to **0**: use the selected field from the matching candle. Set it to **1** for the preceding candle, or another whole number up to **10,000**. For example, Stop Loss **Low**, Bars ago **1** uses the previous candle's Low. **Remove simulation** returns to a conditions-only scan. Simulation settings persist with the draft and named condition sets.

For **Take profit**, choose a field from the matching candle or **1xSL**, **2xSL**, **3xSL**. These multiples use the distance between the actual next-bar entry and Stop Loss. For Long, `TP = entry + multiple × (entry − SL)`; for Short, `TP = entry − multiple × (SL − entry)`. With entry **100** and **2xSL**, a Long SL of **95** gives TP **110**; a Short SL of **105** gives TP **90**. Both levels stay fixed for the trade.

After **Apply conditions**, each match starts an independent simulation of the selected trade type at the **next available closed candle's open**. Duration includes that entry candle. Long requires `SL < Entry < TP`; Short requires `TP < Entry < SL`, with Stop Loss above both Entry and Take profit. Missing or invalid levels cannot produce a winning trade. Older saved conditions without a trade type continue to use Long. Overlapping matches are simulated independently. Only closed bars in the file are used.

An opening gap reaching a level resolves the trade first. Otherwise, reaching SL or TP counts inclusively; when a candle touches both and their order is unknown, **SL wins the tie**. A trade that reaches neither level during its full duration expires. If the file ends first, an unresolved trade is marked as having insufficient future data.

**Matching assets → Profitable, %** reports **TP hits ÷ all matches × 100** for each file. Results start highest first. Click the column heading to alternate between lowest and highest percentage first across all filtered result pages; pending/unavailable percentages stay last. Expand the counts beneath the percentage to see SL hits, expiries, insufficient data, invalid levels and unavailable data. These outcomes stay in the denominator. Tick files or files without the required price fields report simulation unavailability while keeping their condition matches. This is a TP hit rate; position sizing, fees and monetary profit/loss are not calculated. Editing simulation settings does not change existing results until you apply conditions again.

Click a matching asset to open its chart. A **green dot below the original matching candle** identifies each visible match whose simulated trade hit TP, even when the exit occurred outside the displayed window. The selected match keeps its arrow, with its actual prices stacked vertically as **Entry**, **SL**, then **TP** below **Match** when a trade opened. Entry is the next bar’s opening price used by the simulation. **Match Inspection** centers the match with bars three times wider than its fitted view; **Previous match** and **Next match** navigate occurrences. SL hits, expired trades and incomplete or invalid trades have no green dot.

Beside **Period of data**, **Minimum profitability, %** offers **0, 5, …, 100**, defaulting to **85** for new drafts. Matching assets shows files with a TP hit rate **at least** that value, before pagination. Choose **0** to disable the filter; positive values require **Simulate trade**. The filter changes the result view immediately and is remembered in saved conditions. Older rules without a filter retain 0.

#### Save and reuse a condition set

Press **Save as new** in the right-hand **Saved conditions** panel and enter a name to create a new condition. It saves the visual rows, simulation, categories, data period and profitability filter. Click a saved entry to load and highlight it. **Save condition** updates that loaded condition directly, keeping its name and identity; use **Save as new** to keep the original and create another version. Subsequent edits show **Modified draft** inside the highlighted entry.

A completed Analysis records matching assets and historical profitability for saved conditions with compatible rules, simulation and scan scope. Valid results are retained even if unrelated files fail; cancelled/unfinished scans and entirely failed scans preserve earlier evidence. Analyze before or after saving. Copies can reuse compatible recorded results after restart. Changing only the threshold retains the counts; changes to the underlying rules or scan scope need matching Analysis evidence.

Right-click an entry in **Saved conditions** and choose **Rename** to edit its name, or **Delete** to permanently remove that saved set. Rename keeps the saved rules, categories and list position; names must be unique. Both changes persist across restarts and leave the current working rules on the left unchanged. Keyboard users can focus an entry and press **Shift+F10** to open the same menu.

#### Apply, inspect and navigate matches

**Apply conditions** checks **every closed historical bar in downloaded files from the selected categories and data period**. The results list groups occurrences by asset/file and timeframe, showing the asset's full catalog description, match count and first/last occurrence. Progress and per-file errors remain visible. Blank warm-up values cannot match; missing fields or companion histories are reported. Completed files without matches are hidden; per-file failures remain visible.

Analysis reads CSVs without modifying them. Identical legacy datasets for the same asset/timeframe produce **one result and one set of occurrences**; legacy files with different ranges can still appear separately until the next **Refresh**, **Enrich** or **Download** consolidates them. Different timeframes remain separate histories.

Matching assets uses **10 file records per page**. The **Asset category** filter narrows displayed results before pagination; it does not change or rerun the scan. For example, an ARKIUSUSD group displays **ARK Artificial Intelligence & Robotics UCITS ETF** beside its symbol.

![Light-theme Analysis results listing BTCUSD and ETHUSD with occurrence counts and first and last match times](docs/screenshots/screener-results.png)

*This particular daily-history example produced 100 occurrences: 59 in BTCUSD and 41 in ETHUSD. These are historical matches for the pictured data and rule, not current signals.*

Click a result row to open the chart around its match. The popup displays candles or tick prices, a match marker and the available enriched indicators. Use the field checkboxes to choose overlays and oscillator panes; hover to inspect values. **Previous match** and **Next match** move between occurrences, including adjacent result files.

![Light-theme match popup with a highlighted BTCUSD daily occurrence, SMA200, volume, MACD and previous and next navigation](docs/screenshots/screener-match-chart.png)

*Inspect the surrounding bars and indicator values rather than only a match count. The occurrence counter shows your position in the file's matches.*

Analysis is an on-demand historical scan with optional SL/TP simulation. Automatic Telegram monitoring is configured separately in **Live Alerts**; CryptoDesk does not place trades. After refreshing or changing a dataset, press **Apply conditions** again to rebuild results; stale match charts are rejected. Results are paginated without dropping occurrences.

### Live Alerts: monitor saved conditions

1. Save your visual rule sets in Analysis; add **Simulate trade** settings for SL/TP levels. Dukascopy uses corresponding analyzed/downloaded histories. Hyperliquid, Binance and Bybit alerts fetch and retain required bars automatically.
2. Configure **Settings → Telegram Bot**, open the displayed bot in Telegram, press **Start**, and use **Test** to verify your recipient.
3. Open **Screener → Live Alerts → Add alert**. Give it a name and select the saved condition, **H1/D1/W1 period** and **Dukascopy/Hyperliquid/Binance/Bybit source**. Add the same condition again for other sources or periods. The table supports Edit, Remove, individual enable checkboxes and an enable-all checkbox.
4. Click **Start alerts** for the enabled rows. **Stop alerts** pauses the whole list and immediately shows **Stopping...** through cancellation/cleanup; **Check now** checks enabled rows immediately. Existing configurations migrate with their enabled state, original identities, counts and no-resend claims preserved.

Use the **Assets** button in any alert row to inspect its monitored assets in a window. Dukascopy shows recorded Analysis matches and profitability; public sources load their eligible Spot/Perpetual catalog with loading/error feedback. Disabled rows can be inspected too. Viewing assets does not start monitoring or download candles; public catalogs are checked again when alerts run.

CryptoDesk first appends missing closed bars through the check’s execution cutoff, recalculates applied indicators and rebuilds any required recoverable indicator/time fields. Only successfully refreshed and enriched histories are scanned; only a matching latest closed candle can send an alert. Automatic checks begin at the next eligible UTC candle close. Current-bar Weekday/Hour rules narrow that schedule: **weekday = 2** on D1 checks **Wednesday 00:00 UTC**, just after Tuesday’s candle closes; **hour = 8** on H1 checks at **09:00 UTC**. Weekday/hour describe the signal candle’s opening time. Other conditions keep their normal close cadence. **Check now** remains immediate and evaluates all rules on the latest closed candle. A missing newly closed candle is retried every 30 seconds for up to five minutes; older candles are not sent as new scheduled signals. Refresh and delivery still depend on provider availability and request pacing. Missing gaps are downloaded too, but older matching bars are not replayed as alerts. Each alert checks its selected period/source independently. Dukascopy retains the saved condition’s per-period matching assets and profitability filter; public sources check all tradable Spot/Perpetual markets without borrowing Dukascopy profitability. Explicit companion timeframes inside condition operands still use their own histories.

**Check history**, above Recent alerts, shows each named alert’s latest attempt, per-alert **Progress**, distinct assets scanned, next eligible check and confirmed sent count. Scheduled and manual checks run sequentially from the top row: each enabled, eligible alert finishes data preparation and evaluation before the next starts. Queued rows retain their previous attempt details until they begin. The Progress cell shows the current phase, asset and percentage; Stop cancels active and waiting work. Red failed-status text opens error details; Recent alerts shows plain error messages. Counts/status survive restart, and the count includes a signal received by at least one confirmed recipient even if another recipient fails. Alert names remain independent of the saved condition’s name.

Notifications include the asset symbol and full name, named alert and saved-condition names, period, UTC candle-close time, **Entry (signal close)**, **SL**, and **TP**. Entry is an indicative price available when the signal is detected. SL uses the saved field and Bars ago offset; TP uses its saved field or 1xSL/2xSL/3xSL based on this indicative entry, respecting the saved Long/Short direction. Missing or invalid levels are shown as unavailable. Historical simulation continues to use the actual next candle's open. When recorded statistics are available, the notification and recent outcome also show **Profitability: 90.91%, 10 / 11 hit TP**, using the saved historical Analysis counts.

Keep CryptoDesk running and the computer awake with network access. Monitoring resumes at the next UTC candle boundary when an enabled configuration is reopened, without resending already processed candles. A durable delivery claim prevents automatic duplicate sends after restart or an uncertain Telegram response; the status/history shows failed or uncertain deliveries for inspection. A Telegram error stops the batch; correct its cause and use **Check now** to check remaining assets without repeating the failed attempt. Older configurations using one shared period retain it for each condition. Configurations using both shared periods restore stopped so you can review their individual assignments. Provider errors, unavailable histories and missing indicator fields remain visible. This is a notification service, not trade execution.

### How Screener works

1. **Download:** the Go download manager queues symbols and runs the pinned Dukascopy worker. It writes chronological CSVs and saves committed batches for restart recovery.
2. **Enrich:** local indicator workers read those CSVs, calculate fields in chronological order, preserve exact backups and publish completed files. Applied recipes retain the parameters needed for later refreshes.
3. **Refresh:** source history is merged with existing data, then indicator recipes are recalculated over the updated history, including the context needed by recursive indicators.
4. **Analyse:** the engine indexes local numeric data and evaluates the AND rule at each closed bar, aligning companion timeframes without future lookahead. Optional simulations sample SL from the matching or selected earlier bar and enter on the next bar; TP uses a matching-bar field or a multiple of entry-to-SL distance. Disk-backed indexes and bounded caches keep large scans from requiring all histories in memory.
5. **Inspect:** paginated match indexes supply occurrence counts and bounded chart windows. Rule drafts and named sets persist; scan results are rebuilt when requested.

See the [complete Screener guide](APP_README.md#screener) for file formats, checkpoints, backups, limits and error handling.

## Predictions

Open the fixed **Predictions** tab next to Screener. Choose a downloaded asset, its candle period, the latest **512 or 1024 closed bars**, and the number of future bars (**20** by default, **1–256** supported). Click **Start** after model preparation finishes. The chart plots historical Close, the median forecast and a shaded estimated **10th–90th percentile** band. Future points are labelled **+1, +2, …** relative to the final observed closed bar; the app does not guess market holidays or future session dates.

The first visit prepares a private Python/CPU inference runtime and downloads the selected model with progress and cancellation. **Settings → Predictions** defaults to **[Datadog/Toto-2.0-313m](https://huggingface.co/Datadog/Toto-2.0-313m)**; its weights are about **1.2 GB**, with additional runtime storage required. Smaller and larger official Toto 2.0 checkpoints are available in the model selector. Downloads use pinned versions and checksums and can resume after interruption. No global Python installation, GPU or API key is needed. After preparation, inference uses local files without sending your history to a prediction service.

The default Linux model folder is `~/.local/share/cryptodesk/predictions/models`, shown alongside the current folder in Settings and adjustable there. Forecasts are saved independently under `<profile>/predictions/forecasts`, with their creation time, input cutoff, source CSV checksum, model revision, historical context and quantiles. Saved forecasts can be reopened after restart; prediction never adds forecast rows or columns to real CSVs. Use Screener Refresh first when you want newer actual bars.

To delete a saved forecast, right-click its entry in **Saved forecasts** and choose **Remove**. This deletes that forecast snapshot and remembers the change across restarts; actual market data and downloaded models are preserved. If you remove the displayed forecast, the newest remaining forecast opens, or the chart clears when none remain.

These are model estimates, not guaranteed coverage or validated trading signals. Forecast quality on your assets needs separate historical evaluation. See the [Predictions guide](APP_README.md#predictions) for setup, storage and input checks.

## Build from source

CryptoDesk uses **Go + Wails v2 + React/TypeScript + Lightweight Charts v5 + SQLite**. Builds require Go, Python 3.12+, **JDK 17+** (`javac`), and a C compiler/pkg-config for Linux. Linux builds need the GTK3 and WebKitGTK 4.1 development packages; Windows packaging on Ubuntu needs `7z`. Both packages compile the included Java bridge and retain its manifest; pinned SDK files stay in a private build cache and are excluded from release archives. Scripts use pinned project-local Wails and bootstrap a verified local Node/npm bundle if a usable toolchain is absent. They do not install OS packages or change your shell configuration.

```bash
./build.sh                 # Linux executable, standard archive and checksums in the root
./win-build.sh             # Windows x64 portable ZIP, including English WebView2
```

`VERSION` provides the source baseline. Release builds pass `CRYPTODESK_VERSION=X.Y.Z` so packages and manifests carry the release version. Full prerequisites and development instructions are in [APP_README.md](APP_README.md#build-and-develop).

### Updating the Screener downloader

CryptoDesk currently pins **[dukascopy-node 1.51.1](https://github.com/Leo4815162342/dukascopy-node/releases/tag/v1.51.1)** in [screener-runtime/package.json](screener-runtime/package.json) and its lockfile. Release archives already contain this dependency, Node and Chromium. The app imports its private copy directly; `npm install -g`, `npm update` in another folder and standalone `npx dukascopy-node` do not update CryptoDesk. There is no automatic upstream upgrade at app startup.

Version **1.51.1** includes our [plain HTTP 403 handling fix](https://github.com/Leo4815162342/dukascopy-node/pull/265) and upstream [export-widget request headers and tighter 403 handling](https://github.com/Leo4815162342/dukascopy-node/pull/266). CryptoDesk retains shared request pacing, provider cooldowns and saved checkpoints across parallel downloads.

**Check the bundled version.** From an extracted release folder, run:

```bash
# Ubuntu
./screener-runtime/node -p "require('./screener-runtime/node_modules/dukascopy-node/package.json').version"
```

```powershell
# Windows PowerShell
.\screener-runtime\node.exe -p "require('./screener-runtime/node_modules/dukascopy-node/package.json').version"
```

**For an installed release**, close CryptoDesk and install a complete CryptoDesk package that includes the desired downloader version. On Linux, rerun the new archive's `install-user.sh` if using the application-menu installation. On Windows, preserve the portable `data` folder when replacing application files. Keep CSVs, profiles, checkpoints and provider-session files. Replacing only the npm package is insufficient: the executable embeds the expected downloader version and rejects a mismatch.

**For this source checkout**, run the normal Linux build:

```bash
./build.sh
```

Before compiling, the build checks npm's latest stable `dukascopy-node` version. When it is newer, it installs that exact version in a temporary directory and runs the offline Screener runtime tests, public-API checks and catalog validation. Existing asset IDs, category assignments and supported timeframes must remain compatible, and the dependency must use the reviewed Node/Playwright/Chromium combination. Only a passing candidate replaces the source package, lockfile, embedded catalog and local dependencies. The build then packages the matching executable and private runtime. No global npm installation is changed.

If the registry cannot be reached, the build warns and uses the verified existing pin. An incompatible candidate stops the build with an actionable error and leaves the existing dependencies intact. A newer Playwright/browser combination needs reviewed version and checksum updates in [scripts/screener_bundle.py](scripts/screener_bundle.py) before it can be adopted. There is no automatic downgrade or unvalidated fallback to a different package version.

To **build the existing pin without checking npm for updates**, use:

```bash
CRYPTODESK_UPDATE_SCREENER=0 ./build.sh
```

This disables version discovery; initial dependency/toolchain downloads may still need network access. Release CI uses this setting so both operating-system packages and their verification use the same committed dependency. After a local automatic upgrade, review and commit the changed package, lockfile and catalog together to use that version in releases.

To inspect or restore local source dependencies independently:

```bash
source scripts/common.sh
require_node
npm ls --prefix screener-runtime dukascopy-node
npm ci --prefix screener-runtime --ignore-scripts --no-audit --no-fund
```

The Linux build refreshes `.tools/screener-runtime-linux-amd64`, which source-checkout launches prefer when present. Reinstalling only `screener-runtime/node_modules` does not refresh that staged runtime. An explicitly set `CRYPTODESK_SCREENER_RUNTIME` takes priority; it must point to the matching bundle.

For Windows, run `./win-build.sh` on the Ubuntu build host after updating the source pin; it uses the current lockfile and requires `7z`. After building, restart the rebuilt `./cryptodesk` or install the new Linux archive. Rebuilding the checkout does not update a separate application-menu installation. On Windows, extract the new ZIP while preserving its portable `data` folder. Use the bundled-version commands above in the extracted package to confirm the result.

Updating a dependency does not establish that Dukascopy has cleared an HTTP 403; provider access needs a separate successful live check.

## Automatic releases

The [release workflow](.github/workflows/release.yml) runs on pushes to `main`. It builds the standard Linux archive and Windows ZIP and publishes them after checking archive contents, architecture, version, source provenance and checksums. It does **not run test suites**. It increments the highest release tag's patch version, starting at `v0.1.0` when no release exists. Builds do not create source-version bump commits.

The separate [Tests workflow](.github/workflows/tests.yml) runs on pushes to `main`, pull requests and manual dispatch. It runs the Go, runtime, packaging, frontend and browser suites, plus offline checks of the packaged Screener runtime and JForex SDK bridge/bootstrap. Browser and runtime diagnostics are retained as workflow artifacts. Tests and releases run independently: a failing or delayed test run does not block publication.

Release jobs are serialized; reruns recognize published commits, and stale workflow revisions are prevented from publishing. Packages, checksums and `release.json` use versioned filenames. Actual local verification and remaining platform checks are documented in [STATUS.md](STATUS.md).

## Development and verification

```bash
scripts/test.sh                         # Python, Go race/vet, frontend checks and build
cd frontend && npm run test:e2e          # Browser tests with an explicit fixture bridge
# From the repository root:
scripts/smoke-desktop.sh                # Actual Wails/WebKit app, isolated test workspace
go run ./cmd/smoke -duration 65s         # Separate public-exchange live checks
```

Normal builds contain no fixture bridge. Browser tests, documentation screenshots, native desktop checks and live exchange checks are separate evidence; [STATUS.md](STATUS.md) records what has actually passed. See [desktop smoke instructions](docs/DESKTOP_SMOKE.md) and the [screenshot provenance](docs/screenshots/README.md).

The original specification bundle remains at the repository root: [START_HERE.md](START_HERE.md), [SPEC.md](SPEC.md), [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md) and [TEST_PLAN.md](TEST_PLAN.md). Design changes are recorded in [DECISIONS.md](DECISIONS.md).

## License and attribution

CryptoDesk is licensed under [Apache 2.0](LICENSE). Charts use [TradingView Lightweight Charts](https://www.tradingview.com/lightweight-charts/). Screener integrates [dukascopy-node](https://github.com/Leo4815162342/dukascopy-node) and [trading-signals](https://github.com/bennycode/trading-signals). Dependency notices and redistributed licenses are included in [docs/THIRD_PARTY_NOTICES.md](docs/THIRD_PARTY_NOTICES.md) and the release packages. Windows packages also include Microsoft's WebView2 redistribution terms.
