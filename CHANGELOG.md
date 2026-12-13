# 変更点 / Changelog

くわしい変更点です。リリースページには短いまとめを載せています。
Detailed changes. The release pages carry a short summary.

## v1.7.0 (2026-12-14)

### 新しくできること

#### Linux 対応 (x64 / ARM64)
- `mcconv-linux-x64.tar.gz` / `mcconv-linux-arm64.tar.gz` を配ります。ほかのライブラリは要りません。
- 引数なしで起動すると、画面がブラウザで開きます (Windows と同じ画面)。コマンドライン・生成 (`-generate`)・古いワールドの読み込み (`-upgrade-old`) も使えます。
- Raspberry Pi 4 (4GB) でも、生成と変換ができることを確かめています。
- フォルダやファイルを選ぶ窓には zenity か kdialog を使います (どちらも無ければパスを入力)。
- データは `~/.local/share/mcconv` に置きます。mcconv の隣に `mcconv-data` フォルダがあれば、そちらを使います。
- 公式ランチャーのフォルダ (`~/.minecraft`) を見つけて、入っている Java版 の版と、ランチャーの Java を使います (Prism Launcher の Java も探します)。
- Mojang は ARM の Linux 用の Java を配っていないため、ARM では [Eclipse Temurin](https://adoptium.net/) の Java 25 (約 60MB) を Adoptium からダウンロードします。`apt` などで入れた Java 25 があれば、それを使います。

#### ブラウザの画面 (Linux)
- ドラッグ&ドロップした .zip / .mcworld は、mcconv の隣・起動したフォルダ・デスクトップ・ダウンロード・ドキュメント・ホーム・USB メモリから同じファイル (名前・大きさ・日時・最後の 64KB が同じもの) を探し、見つかればコピーせずにその場所から開きます。見つからないときは、ファイルを mcconv に送って一時フォルダに置きます (送っている割合を表示)。
- 送る前に、ファイルと解凍したワールドが一時フォルダに入りきるかを確かめ、入らないときは受け取りません。
- 一時フォルダに置いたものは、変換に失敗したとき・別のファイルを落としたとき・mcconv を閉じたときに消します。強制終了や電源断で残ったものも、次の起動のときに消します。

#### Windows ARM64 版
- `mcconv-windows-arm64.zip` (Snapdragon などの PC 用) を配ります。x64 版と同じく、速い圧縮の部品 (libdeflate) 入りです。

#### ほかのランチャーのワールド
- Prism Launcher・Modrinth App・CurseForge・ATLauncher・GDLauncher のインスタンスのワールドを、一覧に出します (Windows と Linux。Prism は Flatpak 版と、インスタンスの場所を変えた場合も)。カードには「Prism Launcher · インスタンス名」のように出ます。
- 統合版 → Java版 のときは、インスタンスを保存先に選べます。選ぶと、Java版 のバージョンをインスタンスに合わせるよう案内します。

#### 保存先を覚える
- 最後に選んだ保存先を、変換の向きごとに覚えます。そのフォルダが無くなっていたら、ふつうの候補に戻します。

#### ブロックの置き換えのルールを残す
- 今の行に名前を付けて保存し、「保存したルール」から呼び出したり消したりできます。
- `.json` のファイルに書き出したり、読み込んだりできます。読み込めるのは、変換の向きが合う mcconv のファイルだけです。
- コマンドラインでは `-replace @ファイル.json` で使えます。

### 直したこと・変わったこと

#### 生成 (配布マップなど)
- 遅い PC (Raspberry Pi など) で、生成の途中にサーバーが止まる問題を直しました (Paper の見張り役が「固まった」と判断していたため、その時間を延ばしました)。
- 生成に使うサーバーのメモリの上限を、PC のメモリの半分 (1 台あたり最大 8GB) にしました。
- 同時に生成する区画の数を、メモリと CPU から自動で決めます (最大 8。Raspberry Pi 4 の 4GB なら 4)。`-generate-parallel` で指定もできます。
- サーバーが止まったときは、止まった理由の行を出します。
- Java版 のワールドを開いたとき、生成途中のチャンクを調べ終わるまで「変換を開始」を押せないようにしました (調べ終わる前に押すと、生成なしで始まっていました)。
- 生成途中のチャンクは、選んだ次元 (ネザー・エンドも) で調べます。.zip のワールドでも同じです。次元を変えたら調べ直します。次元を 1 つも選ばないと、開始できません。
- すべてのチャンクを飛ばした変換は「失敗」になりました (今までは、変換したチャンクが 0 個でも「完了」と出ていました)。理由と、生成をオンにして変換し直す方法を表示し、空のワールドは消します。一部だけ飛ばしたときは、その数を完了画面に出します。
- 古い形式のワールドを新しくしている間も、速さ (チャンク/秒) を表示します。

#### ダウンロード
- 途中で切れても、受け取った分の続きから最大 5 回やり直します。それでも駄目なときも受け取った分は残し、次の変換で続きから受け取ります。
- 1 分間止まったままのときは、その回をやめてやり直します。
- Java のダウンロード (ファイルが多いもの) も、失敗したときに受け取った分を残し、次は足りないファイルだけを受け取ります。

#### 画面
- 設定は、窓が横長なら左右 2 列にしました (今までは幅 900px 以上のとき)。2 列のときは、左の列とブロックの置き換えの列を別々にスクロールできます。
- 設定を変えるたびに、設定の画面が一瞬消えていた問題を直しました。
- 保存先が無いときは、「変換を開始」を押せないようにしました。「保存するアカウント」の見出しを「保存するアカウント・フォルダ」にしました。
- ファイルを落とした・選んだあと、設定の画面が開くまで「読み込み中」を表示します。
- 失敗したとき、よくある原因 (メモリ不足・空き容量・Java の版・サーバーが起動しない・応答しない・サーバーの中のエラー) ごとに、どうすればよいかを出します。変換が始まってすぐに失敗したときも、「exit status 1」ではなく本当の理由を出します。
- ブラウザの画面: mcconv を 2 回起動すると、前に開いたタブが「HTTP 403」で動かなくなる問題を直しました。

#### 安全
- 細工された .zip / .mcworld や Java のダウンロード情報で、決められたフォルダの外にファイルを書けないようにしました。
- 大きすぎるサイズが書かれた .zip も、空き容量の確認で正しく断ります。

#### 速さ
- .zip / .mcworld のワールドを一覧に出すときと調べるときに、zip の目次を 1 回だけ読みます (今までは最大 16 回)。
- 大きなファイルをコピーするときに、メモリをたくさん使わないようにしました。

---

#### English

- **Linux (x64 / ARM64):** tar.gz builds with no other libraries; started without arguments, the window opens in the browser (the same page as on Windows); the command line, `-generate` and `-upgrade-old` work, also on a Raspberry Pi 4 (4 GB). Dialogs use zenity or kdialog (else you type the path). Data goes to `~/.local/share/mcconv` unless `mcconv-data` sits next to the program. The official launcher's `~/.minecraft` (versions and Java) and Prism Launcher's Java are found; on ARM, Eclipse Temurin Java 25 is downloaded from Adoptium unless a Java 25 is installed.
- **Browser GUI:** a dropped .zip / .mcworld found next to mcconv, in the folder it was started in, the desktop / downloads / documents folders, the home folder or a removable drive (same name, size, time and last 64 KB) is opened where it is; otherwise it is sent to mcconv (with progress) after checking that it fits in the temporary folder unpacked. Files kept there are removed after a failure, when another file is dropped, on quit, and at the next start after a crash.
- **Windows ARM64** build with libdeflate.
- **Third-party launchers:** worlds of Prism Launcher, Modrinth App, CurseForge, ATLauncher and GDLauncher instances are listed (Windows and Linux); for Bedrock → Java an instance can be the save folder.
- **The save folder is remembered** for each direction.
- **Block replacement rules** can be saved by name, exported to / imported from a `.json` file and used on the command line with `-replace @file.json`.
- **Generation:** a slow PC no longer stops the server mid-way (longer watchdog); server memory is half of the PC's (up to 8 GB each); parallel regions are chosen from memory and CPU (up to 8); a stopped server shows why. Start waits for the unfinished-chunk check, which looks at the chosen dimensions (also in a .zip); no dimension, no start. A conversion that skipped every chunk is a failure with a hint (partial skips are counted). The upgrade of old worlds shows its speed.
- **Downloads** resume up to 5 times, keep what they got for the next run, and retry after a minute without progress; the Java download fetches only missing files.
- **Window:** two columns of settings in any landscape window, each scrolling on its own; no blink when a setting changes; no start without a save folder; a loading notice after choosing a file; hints for common failures and the real reason of an early failure; a second mcconv no longer breaks the browser tab with HTTP 403.
- **Safety:** crafted archives or Java download lists cannot write outside their folder; huge declared sizes are refused.
- **Speed:** a .zip's table of contents is read once (was up to 16 times); large files are copied without reading them into memory.

## v1.6.0 (2026-11-29)

### 新しくできること

#### .mcworld / .zip のワールド
- 「ファイルから開く (.mcworld / .zip)」で、ファイルになっているワールドを選べます。ワールドが zip のすぐ中にあっても、フォルダ 1 つ分の中にあっても読めます。
- ワールドのフォルダ・.mcworld・.zip を、画面にドラッグ&ドロップしても開けます。
- 変換が終わったら、「.mcworld として保存」(統合版) /「.zip として保存」(Java版) でファイルとしても保存できます (最初はダウンロードフォルダ)。
- コマンドラインでも、入力に .mcworld / .zip を使えます。出力に `○○.mcworld` / `○○.zip` を指定すると、ファイルとして書き出します。

#### 英語の画面
- 右上の「日本語 / EN」で、画面の言語を切り替えられます。最初は Windows の言語に合わせます。

#### 変換中の画面
- 上に段階の一覧 (ファイルの展開・準備・コピー・生成・変換・仕上げ) が出て、終わった段階に印と、かかった時間が付きます。
- 生成中は「一時停止」と「中止」を選べます。一時停止すると、生成した分を保存してから止まり、「再開」で続きから始めます。中止すると、作りかけのワールドと生成したコピーを消します。
- 確認は、アプリの中に出る確認画面になりました。
- 残り時間の目安が、ころころ変わらないようにしました。

#### 変換の設定の画面
- 横に広いときは 2 列 (右がブロックの置き換え)、狭いときはタブで切り替えます。
- 「使う CPU スレッド」と「メモリの上限」は、スライダーと数値の入力で決めます (メモリは 0 で制限なし)。
- 統合版に変換するときは、保存先を「保存するアカウント」として選びます。
- 「生成途中のチャンクも変換」と「公式サーバーで生成する」は画面から外しました (コマンドラインの `-all-chunks` / `-generate-server official` は使えます)。

#### 安全のための確認
- 変換を始める前に、空き容量が足りるか見積もります。足りないときは、予想必要容量と空き容量を出します。「警告を無視して変換する」で、そのまま変換もできます (コマンドラインでは `-no-space-check`)。
- ゲームで開いたままのワールドは、変換を始める前に止めます。
- コピー中にワールドが変わったときは、そのコピーを使いません。

#### 速さ
- 使う CPU スレッドの初期値から、Core Ultra などの LP E コア (L3 キャッシュの無い省電力コア) を除くようにしました。使うとかえって遅くなるためです。
- 生成に使うサーバーと Java のダウンロードを、ワールドのコピーと同時に進めます。
- 生成のとき、自動では、メモリが 16GB 以上・CPU が 8 スレッド以上の PC だけ、サーバーを 2 台にします。
- 生成中のワールドのコピーも、途中で一時停止でき、次は続きからコピーします。

---

#### English

- **.mcworld / .zip worlds:** open them with "Open a file" (the world may be at the top or one folder down) or by drag and drop; save a converted world as .mcworld / .zip from the result page; the command line takes them as input and writes them when the output is named `NAME.mcworld` / `NAME.zip`.
- **English UI:** a "日本語 / EN" switch; the first time it follows the Windows language.
- **While converting:** a checklist of the steps with their times; pause (saves, then "Resume" continues) and cancel (deletes the partial world and the generated copy) are separate; in-app confirmation dialogs; a steadier remaining time.
- **Settings page:** two columns when wide (block replacement on the right), tabs when narrow; CPU threads and memory limit as a slider with a number box; the unfinished-chunks and official-server switches left the page (CLI flags remain).
- **Checks before starting:** free disk space (warning with the estimated need and the free space, "Convert anyway", CLI `-no-space-check`); a world open in the game is refused; a world that changes while it is copied is not used.
- **Speed:** the default thread count leaves out low-power E-cores; server and Java downloads run while the world is copied; automatic generation uses two servers only with 16 GB of memory and 8 threads; a pause during the copy continues it next time.

## v1.5.0 (2026-11-29)

### 新しくできること

#### 生成途中のワールド (配布マップなど) を、生成し終えてから変換

- 地球マップなどの配布マップには、地形だけが作ってあり、洞窟・鉱石・木などはゲームが後から作るものがあります。これまでは、そのチャンクは変換されませんでした (統合版はこれを作り直さないため)。
- ほとんどのチャンクが生成途中のワールドを選ぶと、「変換の設定」に案内が出ます。「Java版 のサーバーで生成を終わらせてから変換」をオンにすると、サーバーで生成を終わらせてから変換します。Minecraft の利用規約 (EULA) への同意が必要です。
- 生成には、既定で [Paper](https://papermc.io/) を使います (初回だけダウンロード、約 55MB)。使えないときは、公式サーバーを使います。「公式サーバーで生成する」をオンにすると、いつも公式サーバーを使います。
- 大きなワールドは、東西に分けて 2 台のサーバーで同時に生成します。境目は重ねて生成するので、つなぎ目はできません。台数は「自動・1 台・2 台」から選べます。2 台のときは、メモリを約 2 倍使います。
- 元のワールドにあったチャンクだけを変換します。サーバーがまわりに作った余分なチャンクは入れません。
- ワールドのコピーは、元のワールドの隣 (`<ワールド>.mcconv-generate`) に作ります。ワールドの 2〜3 倍の空き容量が必要です。元のワールドは変更しません。
- 途中で中止しても、次に同じワールドを変換すると、続きから始めます。中止すると、サーバーが生成した分を保存してから止まります。変換が終わると、コピーは消します。
- 地球マップ (Earth24k、約 155 万チャンク) は、2 台で生成に約 28 分、変換に約 1 分かかりました。
- コマンドラインでは `-generate -accept-eula` を付けます。`-generate-servers 1|2`、`-generate-server paper|official`、`-keep-generated` も使えます。

---

#### English

- **Finish generating unfinished worlds before converting:** downloadable maps (Earth maps, for example) often contain only terrain; caves, ores and trees are added by the game later, so such chunks were not converted. With the new option (a notice appears when most chunks are unfinished; CLI `-generate -accept-eula`), a copy next to the world is generated with a server first, and only the original chunks are converted.
  - Paper is used by default, the official server when Paper is not available (`-generate-server official` to always use it).
  - Large worlds are generated by two servers at once on overlapping halves, without a seam (`-generate-servers 1|2`; uses about twice the memory).
  - A stopped run continues where it left off; on cancel the servers save first.
  - The whole Earth24k map (about 1.55 million chunks) took about 28 minutes to generate with two servers and about 1 minute to convert.

## v1.4.0 (2026-11-26)

### 新しくできること

#### 古い Java版 のワールドを読み込めるように (1.12.2〜1.21.0)

- Java版 1.21.0 以前のワールドを選ぶと、「変換の設定」に案内が出ます。Minecraft の利用規約 (EULA) に同意すると変換できます。
- mcconv は Minecraft 公式のサーバー (約 60MB) を Mojang からダウンロードします。ワールドのコピーを、サーバーの `--forceUpgrade` で新しい形式に直してから変換します。Java が見つからないときは、Mojang 公式の Java (約 100MB) もダウンロードします。どちらも初回だけです。
- ゲームと同じ仕組みで直すので、ブロック・チェストの中身・看板・モブなどがそのまま残ります。
- 元のワールドは変更しません。コピーは変換が終わったとき、または中止したときに消します。
- 大きなワールドは時間がかかり、PC に負荷がかかります。ワールドと同じくらいの空き容量が必要です。
- 確かめたのは 1.12.2・1.16.5・1.20.4 です。MOD のブロックは公式サーバーで消えます。
- コマンドラインでは `-upgrade-old -accept-eula` を付けます。

#### アドオン・MOD のブロックに置き換えられるように

- 「ブロックの置き換え」で、`minecraft:` 以外のID (例: `addon:custom_block`) を使えます。黄色い注意が出ますが、そのまま変換できます。
- 統合版ではアドオンのブロック、Java版では MOD (Fabric・NeoForge など) のブロックとして書き込みます。
- 置き換え先には状態も書けます: `addon:custom_block[stage=1,open=true]`。書かなかった状態は、ゲームの初期の状態になります。
- 元のワールドにあるアドオン・MOD のブロックを、別のブロックに置き換えることもできます。

#### 養蜂箱・トライアルスポナー・宝物庫の中身

- 養蜂箱とミツバチの巣に入っているミツバチを、両方向で変換するようにしました。これまでは空になっていました。
- トライアルスポナーの設定 (出てくるモブ、通常・不吉の設定) と、宝物庫の設定 (必要な鍵、もらえるアイテムの表) を変換するようにしました。これまでは初期の状態になっていました。
- 変換するのは設定だけです。宝物庫ですでに報酬をもらったプレイヤーなどの記録は、引き継ぎません。

### 直したこと

- 画面の設定 (テーマ、並列数・圧縮・ブロックの置き換えなど) が、アプリを閉じると消えていました。`%LOCALAPPDATA%\mcconv\settings.json` に保存するようにしました。
- 結果画面の「かかった時間」が、コピーやダウンロードの時間を含むようにしました。
- ダウンロード・コピー・ワールドを直す段階の進み具合も、画面に表示するようにしました。

---

#### English

- **Old Java worlds (1.12.2 to 1.21.0):** after you accept the Minecraft EULA, mcconv downloads the official server (and Mojang's Java runtime if no Java is found) and runs `--forceUpgrade` on a copy of the world. The copy is deleted when the job ends or is canceled. Tested with 1.12.2, 1.16.5 and 1.20.4. CLI: `-upgrade-old -accept-eula`.
- **Add-on / mod blocks in replacements:** ids outside the `minecraft` namespace work on both sides. The target can have states, e.g. `addon:custom_block[stage=1,open=true]`.
- **Beehives, trial spawners and vaults:** bees inside hives and nests, trial spawner configs and vault configs are now converted both ways. Only the settings are converted; rewarded players and similar runtime state start fresh.
- **Fixes:**
  - GUI settings are now kept in `%LOCALAPPDATA%\mcconv\settings.json`.
  - The time on the result page now covers the whole job.
  - Download, copy and upgrade steps now show progress.

## v1.3.0 (2026-11-24)

### 画面の変更

#### ワールド選びと設定を別の画面に

- 最初の画面では、ワールドの一覧だけを大きく表示します。
- ワールドを選ぶと「変換の設定」の画面に進みます。変換中の進み具合と結果もこの画面に出ます。
- 左上の「← ワールドを選び直す」で一覧に戻れます。変換中は表示されません。
- 変換が終わったあとの「別のワールドを変換する」でも一覧に戻ります。

#### ブロックの置き換えで選びやすく

- 入力欄を押すと、ブロックの一覧が開きます。
- 各ブロックは「日本語名」と「ID」を並べて表示します (例: バリアブロック `barrier`)。
- ID でも日本語名でも絞り込めます。一致した部分には色が付きます。
- ↑↓ キーで選び、Enter で決定、Esc で閉じます。
- 選んだあとは、行の下に「バリアブロック → 透明な岩盤」のように日本語名で表示します。
- 日本語名は、インストール済みの Java版 の言語ファイルから読み込みます。mcconv には同梱していません。Java版 が入っていない場合は ID だけを表示します。

---

#### English

- The world list and the conversion settings are now separate pages. Choosing a world opens the settings, and "Choose another world" (ワールドを選び直す) at the top left goes back.
- Block replacement: clicking a field opens a block list with Japanese names and IDs. It can be filtered by either and used with the arrow keys, Enter and Esc. The names are read from the installed Java Edition's language file, not bundled.

## v1.2.0 (2026-11-23)

### 新機能: ブロックの置き換え

変換するときに、特定のブロックを別のブロックに置き換えられるようになりました。
例: Java版 → 統合版 で、バリア (`barrier`) を透明な岩盤 (`invisible_bedrock`) にする。

使い方: 「変換の設定」の「ブロックの置き換え」で「行を追加」を押し、左に元のブロックID、右に置き換え先のブロックIDを入力します。

- 左は変換元のエディション、右は変換先のエディションのブロックIDです。入力すると候補が出ます。`minecraft:` は省略できます。
- 向き・上下・水没などの設定は、置き換え先にも同じものがあれば引き継ぎ、なければ初期の状態になります。
- 置き換えたブロックの中身 (チェストのアイテム、看板の文字など) は消えます。
- 存在しないIDは赤字で表示され、直すまで変換を始められません。
- 変換後に、置き換えたブロックの数を表示します。
- 入力した内容は、変換の方向ごとに保存されます。
- コマンドラインでは `-replace barrier=invisible_bedrock,chest=barrel` のように指定します。

### そのほかの変更

- 統合版の全ブロックの一覧を内蔵しました ([GeyserMC/Geyser](https://github.com/GeyserMC/Geyser)、MIT ライセンス)。透明な岩盤のような統合版にしかないブロックも、置き換え先に指定できます。
- 「データを更新」で、このブロック一覧も最新版を取得します。
- `overrides.json` のブロック対応も同じしくみで動くようになりました。向きなどの設定を引き継ぎ、置き換えたブロックの中身は消えます。

### 確認したこと

- Java版 26.2 と 1.21.1 のテストワールドで、置き換えを指定して Java版 → 統合版 → Java版 と往復変換しました。置き換えた数はどちらの方向でも一致し、Java版サーバー (26.2 / 1.21.1) で読み込んでも警告は出ませんでした。
- 統合版サーバー (1.26.66) で、置き換えたブロック (透明な岩盤など) が正しく置かれていることを確かめました。

---

#### English

**New: block replacement.** Chosen blocks can be replaced while converting, e.g. `barrier` → `invisible_bedrock` for Java → Bedrock. Open "Block replacement" (ブロックの置き換え) in the conversion settings, or use `-replace from=to,...` on the command line. Properties the new block has (facing, half, waterlogged, ...) are kept. The contents of replaced blocks are dropped, and the number of replaced blocks is shown afterwards.

The list of every Bedrock block (GeyserMC/Geyser, MIT) is now built in, so Bedrock-only blocks can be targets. `overrides.json` block mappings now use the same mechanism.
