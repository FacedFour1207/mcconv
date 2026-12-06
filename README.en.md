# mcconv — Minecraft Java ⇔ Bedrock world converter

[日本語](README.md) | **English**

mcconv converts **Minecraft Java Edition worlds to Bedrock Edition** and **Bedrock Edition worlds to Java Edition**.
Double-click it, pick a world, press a button — that's it.

- **Fast** — about 130–160× faster than Amulet on the same world. A 6 GB world takes about 30 seconds ([benchmarks](#speed-and-accuracy))
- **Accurate** — converted worlds are checked by loading them in the real Bedrock and Java servers
- **Easy** — a single exe, no installation. It finds the worlds on your PC and saves the result straight into the game's world list

![mcconv window](docs/screenshot.png)

> The app's interface is currently in Japanese. The labels used below are given with their Japanese text.

## How to use

1. Download `mcconv-windows-x64.zip` from [Releases](../../releases) and extract it anywhere. On an ARM PC (Snapdragon and others) use `mcconv-windows-arm64.zip`. For Linux, see [On Linux](#on-linux).
2. Double-click `mcconv.exe`.
   - If "Windows protected your PC" appears, click "More info" → "Run anyway" (shown for apps without a code signature).
3. The Java and Bedrock worlds on your PC are listed. Click the world you want to convert.
   - For a world stored elsewhere, use "Open a folder".
   - A `.mcworld` or `.zip` world can be opened with "Open a file" (the world may be at the top of the archive or one folder down).
   - You can also drag and drop a world folder, `.mcworld` or `.zip` onto the window.
4. The conversion settings page opens. Check the settings and press "Start conversion" (変換を開始).
   - If you picked the wrong world, "Choose another world" (ワールドを選び直す) at the top right goes back to the list.
5. When it finishes, start the game. The converted world is in your world list.
   - "Save as .mcworld" / "Save as .zip" on the result page also saves it as a file (the Downloads folder first).

The original world is never modified. Do not open the world in the game while it is being converted; a world that is open in the game is refused before the conversion starts.

Before starting, mcconv estimates whether there is enough free disk space. If there may not be, a warning appears above the start button; tick "Convert anyway" to go ahead (`-no-space-check` on the command line).

- "日本語 / EN" at the top right switches the language of the app (the first time it follows the Windows language).
- The three buttons at the top right (screen / sun / moon) set the theme: follow the system, light or dark.
- The selected world's thumbnail and version are shown in the conversion settings.
- For Bedrock → Java, the Java version to write is chosen in the conversion settings. Java → Bedrock always writes for the newest Bedrock Edition.
- Worlds newer than mcconv supports show a warning.
- Old Java worlds (1.21.0 and earlier) are first upgraded with the official server (see below).
- "Block replacement" (ブロックの置き換え) converts chosen blocks into other blocks (see below).
- Worlds of Prism Launcher, Modrinth App, CurseForge, ATLauncher and GDLauncher instances are listed too (the card shows the launcher and instance). For Bedrock → Java, an instance can be chosen as the save folder; choose the Java version of that instance then.
- The save folder chosen last is remembered for each direction and chosen again.
- "Advanced settings" (詳細設定) lets you limit the CPU threads and memory used (useful if you want to keep using your PC during a conversion).
- The game version to write can be chosen in the settings (gear icon).

### After a Minecraft update

Open the settings (gear icon) → "Update from installed games" (インストール済みのゲームから更新). mcconv downloads the latest mapping data and supports the new blocks.
For Java Edition, launch that version once in the official launcher first.

## Supported versions

| | Supported |
|---|---|
| Worlds written | Java 26.3 (1.21.1 to 26.2 can also be chosen) / the newest Bedrock (the installed game, else 1.26.60) |
| Worlds read | Java 1.21.1 to 26.3 (1.12.2 to 1.21.0 after an upgrade with the official server, see below) / Bedrock 1.18 or later |
| OS | Windows 10 / 11 (x64 / ARM64; the window uses WebView2, which is built into Windows 11)<br>Linux (x64 / ARM64; the window [opens in your browser](#on-linux)) |

For newer Java versions, mcconv writes the newest save format it knows (26.2), and the game upgrades the world to its own format when it opens it.

### Reading old Java worlds

When a Java world saved by 1.21.0 or earlier (1.12.2, for example) is selected, the conversion settings show a notice.
After you accept the Minecraft EULA and start, mcconv:

1. downloads the official Minecraft server (Java 26.3, about 60 MB) from Mojang (once; kept in `mcconv-data/server`),
2. looks for Java; if neither the official launcher's nor an installed Java is found, it downloads Mojang's official Java runtime (about 100 MB, once; kept in `mcconv-data/runtime`),
3. copies the world next to the output folder (`<output>.mcconv-upgrade`),
4. upgrades the copy with the server's `--forceUpgrade` (the game's own upgrade, so blocks, chest contents, signs, mobs and so on keep their data; the server only listens on this PC and is stopped when done),
5. converts the upgraded copy as usual and deletes it at the end.

- The original world is not changed.
- Large worlds take time and load the PC, and need about as much free disk space as the world.
- Worlds from 1.17 or earlier have no terrain below y 0 (the bedrock floor at y 0 stays the bottom, as in the original).
- Blocks and items added by mods (Forge, ...) are lost with the official server.
- Tested with 1.12.2, 1.16.5 and 1.20.4. Older worlds may work the same way but are not tested.

On the command line, add `-upgrade-old -accept-eula` (`-accept-eula` means you accept the EULA). Without them, old worlds stop with an error.

### Converting unfinished worlds (downloadable maps)

Some downloadable maps (Earth maps, for example) contain only the terrain: caves, ores, trees and so on are added by the game when a player first comes near.
mcconv does not convert unfinished chunks, and Bedrock does not finish them, so such chunks would be empty after a plain conversion.

When most chunks of the selected world are unfinished, the conversion settings show a notice. With "finish generating with a Java server first" turned on, mcconv:

1. prepares the server that generates (by default [Paper](https://papermc.io/), about 55 MB) and Java (once; kept in `mcconv-data/server`). When Paper is not available (for example not yet released for a new version), the official server is used,
2. copies the world next to the original world (`<world>.mcconv-generate`),
3. lets the server finish generating it, 16 x 16 chunks at a time (caves, ores, trees and so on, made by the game itself). Large worlds are split into a west and an east part generated by two servers at the same time (the parts overlap, so there is no seam); choose automatic, 1 or 2 servers,
4. converts the generated copy, only the chunks of the original world (not the extra chunks the server makes around them), and deletes the copy at the end.

- The original world is not changed.
- This takes a long time and loads the PC: part of an Earth map (16,384 chunks) took about 40 seconds with Paper and about 1.5 minutes with the official server (on the PC listed below). It needs 2 to 3 times the world's size in free disk space.
- Two servers use about twice the memory.
- While converting, a checklist shows the steps (prepare, copy, generate, convert, finish) and marks the finished ones.
- During generation you can pause or cancel. Pause lets the servers save what they generated and keeps the copy; "Resume" on the same page continues, and so does converting the same world again later (progress is also saved every 5 minutes; after a crash it continues from the last save). Cancel stops at once and deletes the partial world and the generated copy. Ctrl+C on the command line pauses. If the original world changed, it starts again. Delete the copy with "delete and start over" in the settings, or delete the folder.
- Loaded chunks tick for a short while during generation (water flows, leaves may decay).
- On 4,096 chunks of an Earth map (Earth24k), generating added copper ore (0 to about 330,000), coal ore (about 30,000 to 420,000) and oak logs (188 to about 9,600).

On the command line, add `-generate -accept-eula`.

### Writing older Java versions

When converting Bedrock → Java, older versions such as 1.21.1 can be chosen under "Java version to write" in the conversion settings, or with `-java-version 1.21.1` on the command line.
Blocks, items and biomes that version does not have are replaced with similar ones (for example pale oak → dark oak, pale garden → dark forest), and the replaced blocks are listed after the conversion. Entities that version does not have are not converted.
Sign text, item names, equipment, boats, furnaces, level.dat and the folder layout are written in that version's format too.

### Block replacement

In the conversion settings, open "Block replacement" (ブロックの置き換え), press "Add row" (行を追加), and enter a source block ID on the left and the replacement block ID on the right.
Example for Java → Bedrock: `barrier` → `invisible_bedrock`.

- The left ID is from the source edition, the right ID from the target edition. Clicking a field opens a block list that can be filtered by ID or Japanese name (the names are read from the installed Java Edition), and `minecraft:` can be left out.
- For Java → Bedrock, a Java ID on the right is converted to the matching Bedrock block.
- Properties such as facing, half or waterlogged are kept when the replacement block has them; otherwise it gets its default state.
- The contents of replaced blocks (chest items, sign text, ...) are dropped.
- Unknown IDs are shown in red and must be fixed before converting. The number of replaced blocks is shown after the conversion.
- Only blocks in the world are replaced, not items in inventories.

#### Add-on and mod blocks

Blocks that are not in the list can be used by entering an ID outside `minecraft:` (e.g. `addon:custom_block`). A yellow notice is shown, but the conversion can go ahead.

- On the right (the replacement), the ID is written as given: an add-on (behavior pack) block in Bedrock, or a mod block (Fabric, NeoForge, ...) in Java. Without that add-on or mod the game shows an unknown block (Bedrock) or air (Java).
- On the left (the source block), it replaces add-on or mod blocks in the source world.
- The replacement can have states: `addon:custom_block[stage=1,open=true]`. Without them (or for the states left out) the game uses the default state.
  - In Bedrock, `true` / `false` are written as booleans, whole numbers as numbers and the rest as strings. Quote a value to keep it a string: `label="1"`.
  - In Java, every value is a string.
- States can only be given for add-on and mod blocks. Vanilla blocks take their states from the source block.

On the command line, use `-replace barrier=invisible_bedrock,chest=barrel` (commas inside the states are fine: `-replace "stone=addon:custom_block[stage=1,open=true]"`).

#### Keeping replacement rules

- "Save with a name" keeps the current rows under "Saved rules", to load them again (also for other worlds). × deletes them.
- "Save to a file" writes a `.json` file and "Load a file" reads one, to share the rules or use them on the command line as `-replace @file.json`.
- Rules belong to one direction (Java → Bedrock or Bedrock → Java); a file of the other direction is refused.

## What is converted

- Blocks (every state, including waterlogged blocks) and biomes
- Block entities: chests (including double chests), sign text, banner patterns, bed colors, flower pots, note blocks, heads, spawners, bees in beehives, trial spawner and vault settings, container contents, loot tables, custom names and more
- Items: count, durability, enchantments, potions, names and lore, dye colors, shulker box contents, books
- Entities: mobs, dropped items, minecarts, boats, armor stands, falling blocks, paintings, item frames
- level.dat: name, seed, spawn point, game mode, difficulty, time, weather, main game rules, superflat settings

Information that Bedrock does not store (leaf distance, fence and stair connections, snowy grass, kelp and vine stems, etc.) is calculated during conversion or left for Java Edition to recalculate when it loads the world.

Not converted: player data (inventory, position), villager professions and trades, temporary entities such as arrows.

## Command line

When run with arguments, mcconv converts without opening a window.

```
mcconv [options] <input world> <output world (empty folder)>
mcconv update-data          (update the mapping data after a game update)
```

The edition of the input is detected automatically and it is converted to the other edition. The input may also be a `.mcworld` / `.zip`, and an output named `NAME.mcworld` / `NAME.zip` is written as a file.

| Option | Description |
|---|---|
| `-name NAME` | Name of the converted world (default: the original name) |
| `-dims overworld,nether,end` | Dimensions to convert |
| `-workers N` | Number of threads (default: the CPU threads, without the low-power E-cores of Core Ultra and similar CPUs, which have no L3 cache and slow a conversion down) |
| `-mem MB` | Memory limit (default: no limit; a lower limit makes conversion slower) |
| `-compression -2..9` | Output compression level (default 1; 0 = no compression) |
| `-all-chunks` | Also convert chunks that are not fully generated |
| `-v` | Show the time taken by each step |
| `-java-version 1.21.1` | Java version to write (1.21.1 or later; default: `versions.json`, else the tables' version) |
| `-replace from=to,from=to` | Replace blocks (e.g. `barrier=invisible_bedrock`; source edition ID = target edition ID; add-on / mod IDs with states also work: `stone=addon:custom_block[stage=1]`). `-replace @file.json` uses rules saved from the GUI |
| `-upgrade-old` | Upgrade Java worlds from 1.21.0 and earlier with the official server first (see above) |
| `-generate` | Finish generating unfinished chunks with a server first (see above) |
| `-generate-parallel N` | Tiles of 16 x 16 chunks generated at the same time (default: automatic from the memory and CPU, at most 8; 4 on a 4 GB Raspberry Pi 4) |
| `-generate-server paper` | Server that generates: `paper` or `official` (default `paper`) |
| `-generate-servers N` | Servers generating at the same time (`1` or `2`; default `0` = 2 for worlds at least 8 region files wide) |
| `-no-space-check` | Do not check the free disk space before starting |
| `-keep-generated` | Keep the generated copy (`<input>.mcconv-generate`) after converting |
| `-accept-eula` | Accept the Minecraft [EULA](https://aka.ms/MinecraftEULA) (needed for `-upgrade-old` and `-generate`) |
| `-data DIR` | Folder for settings and updated data (default: `mcconv-data` next to the exe) |

### On Linux

1. Download `mcconv-linux-x64.tar.gz` (on ARM, `mcconv-linux-arm64.tar.gz`) from [Releases](../../releases) and extract it. No other libraries are needed.
2. Run `mcconv` without arguments and the window opens in your browser; it works as on Windows. The command line works as on Windows too.

```
tar -xzf mcconv-linux-x64.tar.gz
./mcconv/mcconv                                            # open the window in the browser
./mcconv/mcconv -name "My World" world_java world_bedrock  # command line
```

About the window:
- mcconv starts a small server that only this PC can reach (127.0.0.1) and opens it in the browser. The address carries a new key every time, so other sites and other PCs cannot use it.
- Closing the browser tab ends mcconv shortly after (a running conversion is finished first). Ctrl+C in the terminal ends it too.
- If no browser opens, open the address shown in the terminal. Without a desktop (over SSH, for example) start it with `mcconv gui`; with a fixed port such as `MCCONV_GUI_PORT=8080`, `ssh -L 8080:127.0.0.1:8080` lets the browser on your own PC use it.
- Folder and file dialogs use zenity or kdialog; without either, you type the path.
- Only .mcworld and .zip files can be dropped (a browser does not tell where a folder is); use "Open a folder" for folders.
- A dropped file is received into the temporary folder (usually `/tmp`) and unpacked there. If the file and the unpacked world would not fit, it is refused before anything is written. To use a place with more room, start it like `TMPDIR=~/mcconv-tmp ./mcconv/mcconv`. The files are removed when mcconv ends.
- The world list shows `~/.minecraft/saves`, the instances of third-party Java launchers (Prism Launcher and others, Flatpak too) and the worlds of the Linux Bedrock launcher (mcpelauncher).
- Settings are saved in `~/.config/mcconv/settings.json`.

Also:

- `-generate` and `-upgrade-old` work as on Windows. When no suitable Java is found, Mojang's official Java is downloaded. Mojang has none for ARM (a Raspberry Pi, for example), so there [Eclipse Temurin](https://adoptium.net/) Java 25 (about 60 MB) is downloaded from Adoptium.
- Ctrl+C while generating pauses (what was generated is saved first). The server used for generating does not get the Ctrl+C, and it stops when mcconv stops.
- A world that a game or server still has open (a lock on `session.lock` / `db/LOCK`) is refused before converting.
- The default thread count, the automatic server count and the free space check use Linux's CPU, memory (including a container's memory limit) and disk information.

### Settings files (mcconv-data folder)

- `versions.json` the Java version the command line writes (the window asks for each conversion; Bedrock is always written for the newest version)
- `tables.json.gz` updated mapping tables (created by `update-data`; the built-in tables are used if it is missing)
- `bedrock_entities.json` Bedrock entity definitions (read from the installed Bedrock Edition)
- `server/`, `runtime/` the official server and Java downloaded to upgrade old worlds (can be deleted; they are downloaded again when needed)
- On Linux, a `mcconv-data` folder next to mcconv is used if there is one, else `~/.local/share/mcconv` (so mcconv also works from a folder you cannot write to).
- `overrides.json` your own ID mappings, for blocks and other IDs missing from the tables:
  ```json
  {
    "blocks":   {"java_to_bedrock": {"minecraft:new_block": "minecraft:bedrock_name"}, "bedrock_to_java": {}},
    "items":    {"java_to_bedrock": {}, "bedrock_to_java": {}},
    "entities": {"java_to_bedrock": {}, "bedrock_to_java": {}}
  }
  ```

## Speed and accuracy

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/bench-en-dark.svg">
  <img alt="Time to convert the same world. Java to Bedrock: mcconv 0.10 s, Amulet 17.0 s. Bedrock to Java: mcconv 0.11 s, Amulet 14.5 s." src="docs/bench-en-light.svg" width="760">
</picture>

### Same world

| Test world (Java 26.2, 734 chunks) | Amulet | mcconv | |
|---|---:|---:|---:|
| Java → Bedrock | 17.0 s | **0.10 s** | about 163× faster |
| Bedrock → Java | 14.5 s | **0.11 s** | about 131× faster |

### Large worlds

| World | Java → Bedrock | Bedrock → Java | Amulet, estimated \*1 |
|---|---:|---:|---:|
| Part of earth_1-500 (6 GB, 487,424 chunks) | **about 25 s** | **about 33 s** | about 3 hours |
| All of earth_1-500 (112 GB, 11,063,296 chunks) | **about 14.5 min** | **about 15 min** \*2 | about 2.5–3 days |

- Converts about **20,000 chunks per second** (Java → Bedrock). It uses every CPU core and stays almost as fast as worlds get bigger.
- Memory use is usually 1.5–6.5 GB. Setting a memory limit in "Advanced settings" keeps it around 1.5 GB (conversion becomes somewhat slower).

\*1 The Amulet figures are estimates from its speed on the test world above (about 43–51 chunks per second); they were not measured.
\*2 Measured without writing the output files, because the output drive did not have enough free space (compression is included). These two rows were also measured before libdeflate was added.

### Accuracy checks

Converted worlds are checked not only by mcconv itself but by loading them in the real game servers.

| Check | Result |
|---|---|
| Loaded in Bedrock Dedicated Server 1.26.52 | Test world and the 6 GB part of earth_1-500 load and shut down without errors |
| Loaded in the Java server (26.2) | Test world and earth_1-500: 0 warnings |
| Round trip Java → Bedrock → Java | 99.92% of 72.15 million blocks match the original. The differences are only information Bedrock lacks (`cave_air` becomes normal air, leaf distance is recalculated, the facing of buttons on the floor) |
| Compared with Amulet's output (Bedrock → Java) | 99.99% match. The difference is leaf distance (Amulet writes 7, the value that makes leaves decay; mcconv calculates it from nearby logs) |

### Why it is fast

- All chunks are sorted in Bedrock's storage order, converted on every CPU core at once, and written straight into the database files (no temporary files, no re-sorting)
- Block conversion results are remembered, so the same block is never converted twice
- A fast library (libdeflate) decompresses and recompresses the data, and block indices are packed with the CPU's SIMD instructions
- Files are memory-mapped, so reading copies less data

### Test environment

- Laptop: Intel Core Ultra 7 255H (16 threads), 64 GB RAM, Windows 11, measured with no other work running
- Amulet: the time of `load_level` → `save` with the amulet-core 1.9.40 Python library (the conversion engine of Amulet Map Editor 0.10). Its version check was relaxed so it could read 26.2 worlds
- Amulet and mcconv were measured on different days. Differences from the PC's state are around 10–20% and do not change the scale of the speed-up
- The charts can be redrawn with `go run ./tools/benchchart`

## Building from source

Requires [Go](https://go.dev/) 1.26 or later.

```
set GOEXPERIMENT=simd
go build -trimpath -ldflags "-H windowsgui -s -w -extldflags=-static" -o mcconv.exe ./cmd/mcconv
go test ./...
```

With a C compiler (such as MinGW-w64 gcc), the build uses [libdeflate](https://github.com/ebiggers/libdeflate) (MIT, bundled in `internal/deflate/libdeflate`) for zlib / deflate, which is about 10% faster and makes the output about 10% smaller.
`-extldflags=-static` links it into the exe, so the result is still a single exe. Without a C compiler (`CGO_ENABLED=0`) a pure Go version is built.

`GOEXPERIMENT=simd` makes the bit packing of block indices (`internal/bitpack`) use the CPU's SIMD instructions (AVX2). It builds without it too; then, and on CPUs without AVX2, the normal code is used.

`-H windowsgui` stops a black console window from appearing on double-click (output is still shown when run from a command line).
The Linux build is built on a Linux with gcc like this. `-tags netgo,osusergo` and `-extldflags=-static` make one file that needs no other libraries.

```
GOEXPERIMENT=simd CGO_ENABLED=1 go build -trimpath -tags netgo,osusergo -ldflags "-s -w -extldflags=-static" -o mcconv ./cmd/mcconv
```

Pushing a tag (such as `v1.0.0`) to GitHub makes Actions build and publish zips for Windows (x64 / ARM64) and tar.gz files for Linux on Releases (`.github/workflows/release.yml`). A tag with a `-`, such as `v1.7.0-beta.1`, becomes a pre-release.

To rebuild the icon and manifest (`cmd/mcconv/rsrc_windows_*.syso`):

```
go run ./tools/genicon cmd/mcconv/winres/icon.png
cd cmd/mcconv && go run github.com/tc-hib/go-winres@latest make --arch amd64,arm64
```

The built-in mapping tables (`internal/translate/data/tables.json.gz`) are made by `tools/gendata` from the sources in [Data sources](#data-sources) and the output of the Java Edition data generator. `mcconv update-data` does the same at run time.

### Layout

- `internal/gui` the window (WebView2; the page is `ui/index.html`). Conversions run the same exe as a child process, which reports progress as JSON
- `internal/translate` loading the tables, converting blocks / items / biomes, upgrading old Bedrock block states, converting text formatting
- `internal/convert` the parallel conversion, block entities, items, entities, leaf distance and similar calculations
- `internal/java`, `internal/bedrock` reading and writing chunks and level.dat for each edition
- `internal/nbt`, `internal/leveldb`, `internal/anvil`, `internal/zfast` NBT, LevelDB, region files, fast deflate decoding
- `internal/update` `update-data` (downloading and building the tables), upgrading old Java worlds with the official server
- `tools/` development tools: building the tables (`gendata`), comparing worlds (`compare`), printing NBT (`nbtdump`) and more

## Data sources

| Data | Source | License |
|---|---|---|
| Java ⇔ Bedrock block, item and biome mappings | [GeyserMC/mappings](https://github.com/GeyserMC/mappings) | MIT |
| Bedrock biome IDs, banner patterns, entity IDs | [pmmp/BedrockData](https://github.com/pmmp/BedrockData) | CC0 |
| List of every Bedrock block and its states | [GeyserMC/Geyser](https://github.com/GeyserMC/Geyser) | MIT |
| Upgrade rules for old Bedrock block states | [BedrockBlockUpgradeSchema](https://github.com/opencollab-incubator/BedrockBlockUpgradeSchema) | CC0 |
| Java block state list | Minecraft's data generator | — |
| Blocks, items, biomes and entities of older Java versions (1.21.1 to 26.1) | [PrismarineJS/minecraft-data](https://github.com/PrismarineJS/minecraft-data) | MIT |

Bedrock entity definitions are not bundled; they are read from the installed Bedrock Edition at run time.
The official server and Java used to upgrade old worlds are not bundled either; they are downloaded from Mojang when needed.

## License

mcconv is free, including for commercial use. However, the [mcconv License](LICENSE) does not allow modification or redistribution.

- **No modification or redistribution** — please do not distribute modified versions or the exe elsewhere. To share mcconv, link to this repository
- **Credit (optional)** — not required, but if you publish converted worlds or use mcconv in videos or articles, a credit such as `World converted with mcconv by FacedFour1207` with this repository's URL is appreciated

The bundled libraries (klauspost/compress, libdeflate, go-webview2, etc.) and data are under their own licenses ([THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)).

NOT AN OFFICIAL MINECRAFT PRODUCT. NOT APPROVED BY OR ASSOCIATED WITH MOJANG OR MICROSOFT.
Minecraft is a trademark of Mojang Synergies AB.
