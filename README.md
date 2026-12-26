# TI-99/4A Software Organizer

Turn a folder of TI-99/4A downloads into an organized library. `ti99-organizer` recognizes 48,260 items by content, so even a file named `001.dsk` can get a meaningful title.

It skips duplicates, keeps cartridge pairs and multi-disk sets together, and extracts BASIC programs while keeping the disk images. Your originals stay untouched.

## Install

With Go 1.25 or newer, run

```sh
go install github.com/Distortions81/ti99-organizer@latest
```

## Organize your collection

```sh
ti99-organizer "./Downloads" "./Library"
```

The first argument can be a folder, ZIP, single file or direct download URL. Choose a fresh destination outside the source folder. Omit the destination to use the current directory.

The organizer sorts software by subject under `BASIC`, `XBASIC`, `CARTS` and `DISKS`, creating only the folders it needs.

Add `-dry-run` before the source to preview file counts. Run `ti99-organizer -h` for all options.

[MIT License](LICENSE)
