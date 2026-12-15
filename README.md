# BurstPick

BurstPick helps you review bursts, keep your best photographs, and move rejects to macOS Trash. It runs locally from one executable, with a browser interface. Photos and analysis stay on your Mac.

| Grid view | Single-image view |
| --- | --- |
| [![Compare four photos from a burst with focus scores and a suggested keeper](doc/screenshots/grid.png)](doc/screenshots/grid.png) | [![Review one photo with the burst filmstrip and Keep selected](doc/screenshots/single-image.png)](doc/screenshots/single-image.png) |

## Start

Double-click `burstpick`, or run:

```sh
~/Develop/burstpick/burstpick
```

Click **Open folder** to choose a folder. BurstPick remembers your settings and last folder on the next launch. Reopening a folder selects the last photo you reviewed and its burst. If that photo is missing or filtered out, review starts at the first visible group. Only that folder's top level is scanned. Added or removed images update the grid and sidebar automatically.

Optional command-line options:

```sh
./burstpick "/path/to/photos"
./burstpick --no-open --port 8765
./burstpick --help
```

Use the URL printed by the running app. Closing its browser tab leaves it running; Ctrl+C in its terminal stops it.

## Review

Choose **Whole folder** to include individual shots, or **Bursts only** to review bursts. Use the **Continuous review** icon in the top header (or beside the individual viewer’s filename) to review all photos in the current filter together. The icon turns green in Continuous mode; previews load near the visible area and unload as you move away. Left/Right continues across bursts; the individual view shows your position in the full sequence and a scrollable preview strip with gray burst dividers. Toggle it off to review one burst at a time. Each photo starts **Undecided**. Use **Delete / Undecided / Keep** in its header; you can keep multiple photos. Choosing Keep as the first decision in an untouched burst marks the other photos Delete by default. Disable that behavior in Settings. Existing Keep or Delete decisions prevent automatic marking.

Click the circled **i** on a photo or press **I** to show camera settings and a brightness histogram in both views. ISO values of 10,000 and above show whole thousands (12,800 appears as 12k). Hover over the ISO value to see the exact number, or over the metering and flash icons to see their modes. A lightning bolt means the flash fired, a crossed bolt means it didn’t, and **A** indicates automatic flash. The histogram represents the entire preview even when zoomed in. A dash means the setting is unavailable. Click the circled **×** or press **I** again to hide the panels.

Click a photo or press Enter to open the full-window viewer. Pinch to zoom, drag to pan, and use **Fit** or **0** to reset. At 100%, one original image pixel maps to one screen CSS pixel. Focus score and subject details appear below each grid photo and beneath the filename in the viewer.

**Analyze all / Stop analysis** checks the folder while you continue reviewing. **Analyze** checks just the current group; it is hidden when automatic analysis is enabled. **Keep suggested** keeps the golden-star photo. **Delete all** and **Keep all** change the current group's decisions.

| Shortcut | Action |
|---|---|
| Left / Right | Select another photo within the group |
| Up / Down, or Shift+Left / Right | Move between groups |
| X / U / C | Mark focused photo Delete / Undecided / Keep |
| Shift+X / U / C | Mark and advance to the next photo, crossing groups |
| Cmd+X / Cmd+C | Mark the entire group Delete / Keep and advance to the next group |
| Cmd+Backspace | Immediately move the focused photo and its companions to Trash |
| Enter | Open the focused grid photo |
| I | Show or hide image info in the grid and viewer |
| F | Show or hide the analyzed focus area in the viewer |
| 0 | Fit the focused photo |
| / | Show or hide keyboard shortcuts |
| Esc | Close the viewer or dialog |

The focus area starts hidden each time you open the viewer. Press **F** once to show it as you browse. If analysis is still running, the box appears when the result is ready.

Command shortcuts leave normal text editing alone. Holding a destructive command does not repeatedly delete photos. At the last group, group-marking shortcuts stay there after applying the decision.

## Trash and Undo

The top header's Trash icon confirms all marked photos, including hidden single shots. Switch the confirmation between a filename **List** and a full-window preview **Grid**. List rows include thumbnails. Use the small Undo button on a row or grid preview to return that photo and its companions to Undecided and remove them from the pending deletion. The group Trash icon shows marked/total, such as `2/3`, and moves that group's marked photos immediately without confirmation. Cmd+Backspace also skips confirmation, including for a previously kept photo.

RAW/JPEG pairs move together. Matching DxO `.dop`, Lightroom/Camera Raw `.xmp` / `.acr`, and Affinity `.afphoto` / `.af` files move with the image. Both `IMG_1234.xmp` and `IMG_1234.ORF.dop` naming styles work. Unrelated names and shared catalogs stay in place.

Everything goes to **system Trash**. **Undo** restores the last batch and its companion files, including after restarting. Restore will not overwrite existing files. BurstPick has no Empty trash button; emptying Trash in Finder prevents later recovery.

Status messages appear briefly at the bottom and disappear after five seconds.

## Grouping and saved work

BurstPick prefers OM/Olympus sequence metadata. Ricoh drive mode helps distinguish single shots from continuous shooting. When a sequence counter is unavailable, Settings bounds the first-to-last burst duration and the gap between neighboring images; both default to one second. Photos without capture timestamps use file modification time and show a warning.

Choices and cached analysis are saved in `.burstpick-state.json` in the photo folder. Undo history is kept in `.burstpick-trash`; settings and the last folder are in `~/Library/Application Support/BurstPick/settings.json`.

Recognizes OM/Olympus ORF, Ricoh DNG, Pentax/Ricoh PEF, JPEG, HEIC, PNG, TIFF and other common RAW extensions. Actual decoding depends on your macOS camera support. E-M5 Mark II ORF and Ricoh GR IIIx DNG have been tested with real files.

## Build from source

Requires macOS, Xcode command-line tools and Go 1.23 or later:

```sh
./build.sh
```

The result is `./burstpick`; run it right away or copy that single executable wherever you want to run it. Contributor details are in [development](doc/development.md) and [testing](doc/testing.md). Agents should start with [AGENTS.md](AGENTS.md).
