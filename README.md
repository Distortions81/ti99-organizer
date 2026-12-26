# TI-99/4A Software Organizer

Turn a folder of TI-99/4A downloads into an organized library. `ti99-organizer` recognizes 48,260 items by content, so even a file named `001.dsk` can get a meaningful title.

It skips duplicates, keeps cartridge pairs and multi-disk sets together, and extracts BASIC programs while keeping the disk images. Your originals stay untouched.

## Install

[Download for macOS, Linux or Windows](https://github.com/Distortions81/ti99-organizer/releases/latest) and unpack the archive. Run `./ti99-organizer` from that folder in a terminal, or `.\ti99-organizer.exe` in PowerShell.

Or install with Go 1.25 or newer.

```sh
go install github.com/Distortions81/ti99-organizer@latest
```

## Organize your collection

```sh
ti99-organizer "./Downloads" "./Library"
```

The first argument can be a folder, ZIP, single file or direct download URL. Choose a fresh destination outside the source folder. Omit the destination to use the current directory.

Add `-dry-run` before the source to preview file counts. Run `ti99-organizer -h` for all options.

## Example results

For this example, we gave five files generic names to see what the organizer could identify by content.

| In `Downloads/` | In `Library/` |
| --- | --- |
| `game.bas` and its duplicate `copy.bas` | `BASIC/Puzzle & Strategy/Hangman.BAS` |
| `romC.bin` | `CARTS/Space/Parsec.C` |
| `romG.bin` | `CARTS/Space/Parsec.G` |
| `001.dsk` | `DISKS/Puzzle & Strategy/Yahtzee.DSK` |

The organizer also extracted two Extended BASIC programs from the Yahtzee disk and kept the disk image intact.

```text
XBASIC/Graphics & Demos/Rotate.XB
XBASIC/Puzzle & Strategy/Yahtxb.XB
```

[MIT License](LICENSE)
