// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
	"github.com/DeLFuS77/maxpack/gui/internal/system"
)

// Mode is what is done and where it goes.
type Mode string

const (
	ModeExfat    Mode = "exfat"    // compress to one .exfat image per game, which MaxPack for the console, ShadowMountPlus and Kraken Mount play
	ModeP5z      Mode = "p5z"      // compress to an installer, one .p5z
	ModeFolder   Mode = "folder"   // compress to a folder to play from the USB
	ModeOriginal Mode = "original" // unpack to the original dump
	ModeConsole  Mode = "console"  // unpack to a folder for the console
	ModeVerify   Mode = "verify"   // only check
	ModeRepair   Mode = "repair"   // repair a .p5z with its repair data (PAR2), then check it
	ModeProtect  Mode = "protect"  // check a .p5z, then add repair data to it
	ModeAddDLC   Mode = "add_dlc"  // put DLC into a .p5z already made, by appending to it
	ModeUpdate   Mode = "update"   // a .p5z becomes a new dump of its game: only what it changes is added
	ModeCompact  Mode = "compact"  // a .p5z that grew copied without the room it no longer uses, verified, in its place or in another folder
	ModeConvert  Mode = "convert"  // a .p5z made into an .exfat, its packs copied as they are, in the destination or next to it (never saved)
	ModeSend     Mode = "send"     // a .p5z goes to MaxPack for the console, which verifies it when it has it
	ModeFfpkg    Mode = "ffpkg"    // compress to one .ffpkg (UFS2) image per game
	// a .p5z, or a MaxPack image of the other format, made into a .ffpkg, its packs copied as they are (never saved)
	ModeConvertFfpkg Mode = "convert_ffpkg"
	ModeFfpfs        Mode = "ffpfs" // compress to one .ffpfs (PFS) image per game
	// a .p5z, or a MaxPack image of another format, made into an .ffpfs, its packs copied as they are (never saved)
	ModeConvertFfpfs Mode = "convert_ffpfs"
	ModeFfpfsc       Mode = "ffpfsc" // the game's original files into an .ffpfsc (a PFS container), compressed
	ModePkg          Mode = "pkg"    // the game's original files into a .pkg (a PS5 package the console installs), Kraken-compressed
)

// imageFormat is the image a mode writes: its extension, the engine's flag and the kind info --json gives it.
type imageFormat struct{ ext, flag, kind string }

// imageFormats are the images of the modes that write one, compressed or converted (an .ffpfsc is never converted).
var imageFormats = map[Mode]imageFormat{
	ModeExfat: {".exfat", "--exfat", "exfat"}, ModeConvert: {".exfat", "--exfat", "exfat"},
	ModeFfpkg: {".ffpkg", "--ffpkg", "ufs2"}, ModeConvertFfpkg: {".ffpkg", "--ffpkg", "ufs2"},
	ModeFfpfs: {".ffpfs", "--ffpfs", "pfs"}, ModeConvertFfpfs: {".ffpfs", "--ffpfs", "pfs"},
	ModeFfpfsc: {".ffpfsc", "--ffpfsc", "pfsc"}, ModePkg: {".pkg", "--pkg", "fpkg"},
}

// writesImage tells whether a mode writes an image (an .exfat, a .ffpkg, an .ffpfs or an .ffpfsc), compressed or
// converted.
func writesImage(m Mode) bool {
	_, ok := imageFormats[m]
	return ok
}

// ffpkgMode tells whether a mode writes a .ffpkg.
func ffpkgMode(m Mode) bool { return m == ModeFfpkg || m == ModeConvertFfpkg }

// pfsMode tells whether a mode writes a PFS image: an .ffpfs, compressed or converted, or an .ffpfsc.
func pfsMode(m Mode) bool { return m == ModeFfpfs || m == ModeConvertFfpfs || m == ModeFfpfsc }

// isConversion tells whether a mode converts (packs copied as they are, nothing compressed again).
func isConversion(m Mode) bool {
	return m == ModeConvert || m == ModeConvertFfpkg || m == ModeConvertFfpfs
}

// takesRepair tells whether what a mode makes gets repair data (Options.Repair): a .p5z or an image compressed, never
// a folder, a .pkg nor a conversion.
func takesRepair(m Mode) bool { return Compresses(m) && m != ModeFolder && m != ModePkg }

// gameFilesOnly tells whether a mode writes the game's own files only (an .ffpfsc, a .pkg): no level, packs, runtime nor DLC.
func gameFilesOnly(m Mode) bool { return m == ModeFfpfsc || m == ModePkg }

// dlcNotIn is the code that says a mode takes no DLC ("dlc_not_in_ffpfsc", "dlc_not_in_pkg").
func dlcNotIn(m Mode) string {
	if m == ModePkg {
		return "dlc_not_in_pkg"
	}
	return "dlc_not_in_ffpfsc"
}

// fat32Max is the most a file may have on FAT32 (4 GiB less one byte).
const fat32Max = 1<<32 - 1

const mib = uint64(1) << 20

// exfatRoom is what an .exfat takes beyond the game it holds (made): the free clusters it ends with, 0.5 % of
// it from 64 MiB to 512 MiB, which the engine's truncate allocates on NTFS; its FAT, 4 bytes a cluster of
// 64 KiB; 1 MiB for the rest (the boot region, the bitmap, the folders); and a cluster for each of the files
// of the game (files), the most the end of a file can leave unused, for 4096 files at most (256 MiB): the
// count of info --json takes in the files that go into packs, which are not stored one by one.
func exfatRoom(made, files uint64) uint64 {
	free := min(max((made+199)/200, 64*mib), 512*mib)
	return free + made/16384 + mib + min(files, exfatSlackFiles)*64*1024
}

// exfatSlackFiles is the most files exfatRoom gives a cluster of slack.
const exfatSlackFiles = 4096

// pfscRoom is the most an .ffpfsc of a game may take (Ruling 4, F14), an upper bound as its blocks are stored as they
// are when zlib does not make them smaller: the game's files unpacked; for each of its files 128 KiB, which holds its
// end rounded up to a block of 64 KiB and its share of the inodes and folders; the table of its blocks, 8 bytes each
// of 64 KiB (its size / 8192); and 1 MiB for the rest of the inner image.
func pfscRoom(it Item) uint64 {
	game := max(it.OriginalSize, it.UnpackedSize)
	return game + it.Files*128*1024 + game/8192 + mib
}

// pkgRoom is the most a .pkg of a game may take (Ruling 3), an upper bound, as a package is never larger than its game
// stored. To the game's size it adds: 128 KiB for each file (its end rounded up to a block of 64 KiB, and 64 KiB for a
// folder, the folders counted as many as the files); the game's size / 1024, for what grows with the game itself, the
// outer image's signature tables (36 bytes for each block of 64 KiB) and the layout map's records (9 bytes for each
// block of the game, of at most 256 KiB), together about 1/1700 of it; and 64 MiB for the rest.
func pkgRoom(it Item) uint64 {
	game := max(it.OriginalSize, it.UnpackedSize)
	return game + it.Files*2*64*1024 + game/1024 + 64*mib
}

// Item is a game the user gave. ContentID is the one of its param.json ("EP0001-PPSA10001_00-..."),
// which tells its region; "" when it is not known. Kind is what the engine says it is: "folder",
// "p5z" or an image ("exfat", "ufs2", "pfs", or "pfsc" for a PFS container); Inner, for a container,
// the image that holds the game, and Compressed, whether reading it decompresses PFSC blocks.
// OriginalSize is the size of the game, which for a compressed image is more than its file takes;
// ImageSize, what the file of an image takes on disk (0 for a folder or a .p5z). Completeness is
// whether it has every file of the list it carries, nil when the engine does not say it.
//
// Content is "dlc" for a DLC (a package of additional content, or a dumped DLC folder), which is never
// compressed alone but with its game, "game" or "" for a game; DLCData, a DLC with files of its own
// (else a license only). DLC are the DLC a game carries already (a .p5z made with them). AddDLC are the
// DLC to compress into it (their paths, as the page gives them), and AddDLCSize what they take.
//
// A .p5z can grow (see grow.go): Grow are the DLC to add to it, or the new dump of it, and Force says
// to update it even when more than half of the game changed (with DLC: that a file of a dlc_emu setup
// takes the place of the one the game has). Grown is how many times it grew,
// UnusedBytes what of it nothing uses any more, and Recovered that the engine found an append to it
// that had stopped, and undid it, when it read it.
//
// Packs is what a game packed already (not a .p5z) is packed with: "zstd" (ampr_zstd.index, as Dump
// Forge, Alembic or a folder for the console have it) or "lz4" (ampr_assets.index, as ampr_emu and
// exFAT2AMPR make it), which Compress compresses from the files it was made of; "" for none. PackedLevel
// is the zstd level of its packs, and UnpackedSize what its files take unpacked (0 when it is not packed).
//
// MaxpackImage is an image (.exfat, .ffpkg, .ffpfs or .ffpfsc) MaxPack made, whose maxpack.sums the engine read (else
// another tool's, which cannot be verified), and NotStored how many files of its dump it does not keep (the ones
// MaxPack replaces with its own, which only a .p5z keeps).
type Item struct {
	Path, TitleID, Name, Version, Kind string
	Inner                              string
	Compressed                         bool
	ContentID                          string
	OriginalSize                       uint64
	ImageSize                          uint64
	HasZstdRuntime                     bool
	Packed                             bool
	Packs                              string
	PackedLevel                        int
	UnpackedSize                       uint64
	Icon                               string
	Completeness                       *Completeness
	Content                            string
	DLCData                            bool
	DLC                                []DLC
	AddDLC                             []string
	AddDLCSize                         uint64
	Grow                               []string
	Force                              bool
	Grown                              uint32
	UnusedBytes                        uint64
	Recovered                          bool
	MaxpackImage                       bool
	NotStored                          uint64
	// NotStoredForPkg is how many of the files a package needs a MaxPack image does not keep (0: it can make one)
	NotStoredForPkg uint64
	// Files is how many files the game has, as info --json says it (0 when it is not known)
	Files uint64
	// Watched: the watched folder brought it (see watched.go): its original always stays
	Watched bool
	// To is what the game becomes in Convert (a To* value, see to.go), "" for any other section. What it can become
	// is Destinations (Ruling 1); the mode it runs with, PairMode (Ruling 2); an empty one is DefaultTo (Ruling 3)
	To string `json:",omitempty"`
	// UpdateOf, for a game of Convert: the older .p5z of its game it updates in its place with only what changed (as
	// Details › Update the game… does), instead of being compressed whole (see UpdateTarget). "" compresses it.
	UpdateOf string `json:",omitempty"`
}

// DLC is a DLC a game carries, as info --json says it: its content ID and, when it has files of its
// own (Data), the folder they are in and what they take; else it is a license only.
type DLC struct {
	ContentID string
	Data      bool
	Folder    string
	Size      uint64
}

// IsDLC tells whether the item is a DLC, not a game.
func (it Item) IsDLC() bool { return it.Content == "dlc" }

// PackedZstd tells whether it is a game packed already with zstd packs, which Compress compresses from
// the files it was made of: compressed again, or with its packs kept (Options.KeepPacks).
func (it Item) PackedZstd() bool { return it.Kind != "p5z" && it.Packs == "zstd" }

// PackedAlready tells whether it is a game packed already with zstd or LZ4 packs, which Compress
// compresses from the files it was made of, its runtime left out (LZ4 chunks cannot go into what it
// makes as they are: such a game is always compressed again).
func (it Item) PackedAlready() bool {
	return it.Kind != "p5z" && (it.Packs == "zstd" || it.Packs == "lz4")
}

// CannotCompress tells whether it is compressed in a way Compress does not take: a .p5z, or the packs of
// a game an engine that did not say them saw.
func (it Item) CannotCompress() bool { return it.Packed && !it.PackedZstd() }

// dlcOf reads the "dlc" list of info --json (nil when there is none).
func dlcOf(info map[string]any) []DLC {
	raw, ok := info["dlc"].([]any)
	if !ok {
		return nil
	}
	list := []DLC{}
	for _, entry := range raw {
		d, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		id, _ := d["content_id"].(string)
		data, _ := d["data"].(bool)
		folder, _ := d["folder"].(string)
		size, _ := d["size"].(float64)
		list = append(list, DLC{ContentID: id, Data: data, Folder: folder, Size: uint64(size)})
	}
	return list
}

// Completeness is a game against a list of its files, as the engine says it. Source is the list:
// "playgo", the file list of its package's image that the game carries
// (sce_sys/playgo-hash-table.dat), whose hashes have no names, so Missing is a count; or
// "dump_index", without that table, the list the dump tool wrote (ampr_emu.index), which tells
// whether the copy has every file the dump tool wrote (Missing) with its size (SizeMismatch). Neither
// proves more than what it lists, and a dump without the table is normal. TableRebuilt (#11): the
// engine says the PlayGo table was remade by whatever built the package (the game is a .pkg), so it
// lists the files that were there when it was built. With no list, or one it cannot use, it is not Checkable
// and Reason says why ("no_table", "unknown_format", "damaged", "unreadable", "dump_index_damaged",
// "dump_index_mismatch", "dump_index_packed"). Extra are files of the game that the list does not
// have; Leftover, what dump tools leave behind (a decrypted/ folder, *.auth_info), which only the
// table proves are not the game's. MissingPaths and MismatchPaths, against the dump tool's list only,
// are the paths of every file missing and of every one of another size, for the card of Details to
// list when asked; a report or History never names a file. DumpBackups (#7), against the dump tool's
// list only, are the backups it listed and deleted after (<name>.bak, <name>.bak_YYYYMMDD_HHMMSS):
// not missing, which a game does not need to run; BackupPaths are their paths, for the card as well.
type Completeness struct {
	Checkable                    bool
	Reason                       string
	Source                       string
	TableRebuilt                 bool
	Listed, Present, Missing     uint64
	SizeMismatch                 uint64
	ExtraCount, ExtraBytes       uint64
	LeftoverCount, LeftoverBytes uint64
	MissingPaths, MismatchPaths  []string
	DumpBackups                  uint64
	BackupPaths                  []string
}

// MissingFiles is how many files of its list the game lacks: 0 when that is not known.
func (c *Completeness) MissingFiles() uint64 {
	if c == nil || !c.Checkable {
		return 0
	}
	return c.Missing
}

// DumpTool tells whether it was checked against the dump tool's list, not the PlayGo table.
func (c *Completeness) DumpTool() bool { return c != nil && c.Checkable && c.Source == "dump_index" }

// completenessOf reads the "completeness" object of info --json (nil when there is none).
func completenessOf(info map[string]any) *Completeness {
	raw, ok := info["completeness"].(map[string]any)
	if !ok {
		return nil
	}
	number := func(key string) uint64 { n, _ := raw[key].(float64); return uint64(n) }
	checkable, _ := raw["checkable"].(bool)
	reason, _ := raw["reason"].(string)
	source, _ := raw["source"].(string)
	rebuilt, _ := raw["table_rebuilt"].(bool)
	paths := func(key string) []string {
		list, _ := raw[key].([]any)
		var out []string
		for _, v := range list {
			if p, ok := v.(string); ok {
				out = append(out, p)
			}
		}
		return out
	}
	return &Completeness{Checkable: checkable, Reason: reason, Source: source, TableRebuilt: rebuilt && source == "playgo", Listed: number("listed"), Present: number("present"),
		Missing: number("missing"), SizeMismatch: number("size_mismatch"), ExtraCount: number("extra_count"),
		ExtraBytes: number("extra_bytes"), LeftoverCount: number("leftover_count"), LeftoverBytes: number("leftover_bytes"),
		MissingPaths: paths("missing_paths"), MismatchPaths: paths("mismatch_paths"),
		DumpBackups: number("dump_backups"), BackupPaths: paths("backup_paths")}
}

// Options are what the user chose for a queue.
type Options struct {
	Mode          Mode
	Dest          string
	Level         int
	Threads       int
	Runtime       string
	ContinueFat32 bool
	// Originals is what becomes of a game once its .p5z or folder is made, verified and in its
	// place, only when compressing: OriginalsKeep, OriginalsTrash or OriginalsDelete
	Originals string
	// OriginalsNoBin: with OriginalsTrash, the originals that cannot go to the recycle bin (their
	// drive has none, or they do not fit in it) are deleted for good; else they stay
	OriginalsNoBin bool
	// LowPriority runs the engine below the other programs (see core.RunOptions)
	LowPriority bool
	// NameTemplate names a .p5z, an .exfat or a .ffpkg (ExfatStemMax bytes at most before its extension) and an
	// unpacked original (see NameOf); "" is DefaultTemplate. A folder for the console is named by its
	// TITLE_ID whatever it says
	NameTemplate string
	// Repair is the repair data each .p5z gets once it is made, verified and in its place
	// (ModeP5z), or that is added to each one (ModeProtect), as a percentage of it: 1, 5 or 10; 0 is
	// none. The room of an .exfat (ModeExfat) counts it as a .p5z's does. A folder never has any
	Repair int
	// KeepLeftovers keeps, when compressing, what dump tools leave behind (a decrypted/ folder,
	// *.auth_info). Else the engine leaves it out (--leave-out-leftovers), and only when the game's
	// own list of the original package's files proves it is not the game's: with no list, it stays
	KeepLeftovers bool
	// KeepPacks keeps the packs of a game packed already with zstd packs (--keep-packs): their chunks go in
	// as they are, at their level, which is faster; else it is compressed again at Level, which is smaller
	KeepPacks bool
	// Console is the address of MaxPack for the console (its IP address, as Settings has it) and Drive the
	// drive of it a .p5z goes to ("" for the engine's choice), for ModeSend. ConsoleCode, the pairing code,
	// is taken from Settings by the window, never from the page, and goes to the engine in its environment
	Console     string
	Drive       string
	ConsoleCode string `json:"-"`
	// DropBackups, for ModeCompact (Remove from the file…, #9): the copy also has the dump backups out of the dump
	// tool's list the .p5z keeps (--drop-backups)
	DropBackups bool
}

// What becomes of the original of a game once its new one is checked (Options.Originals).
const (
	OriginalsKeep   = ""
	OriginalsTrash  = "trash"  // to the recycle bin of the system
	OriginalsDelete = "delete" // deleted for good
)

// The names of what a queue writes apart: the new one while it is made and verified, and the old
// one it replaces while the new one takes its place. Both end with the game; one a crash leaves
// is found at the next start (see Leftovers).
const (
	TmpSuffix = ".maxpack-tmp"
	OldSuffix = ".maxpack-old"
)

// Plan is what will be done with one game: where it goes, what it replaces, what to tell the
// user and, if it cannot be done, why not. Block is "same_as_source", "no_space", "fat32_too_big"
// or, for an .exfat, "fat32_too_big_exfat" (a .ffpkg's, "fat32_too_big_ffpkg"; an .ffpfs's or an .ffpfsc's,
// "fat32_too_big_pfs"; "" when it can go); in a queue of Convert, also why its pair cannot be (PlanTo).
// Warnings are "fat32" (an .exfat's is "fat32_exfat", a .ffpkg's "fat32_ffpkg", a PFS image's "fat32_pfs": on
// FAT32, a .p5z of a game over 4 GiB less one byte, an image whose file, the game and exfatRoom, or pfscRoom, is),
// "needs_runtime" (only for a folder and an image), "may_not_fit", "duplicate_target", "no_title_id" (only for a
// .p5z) and "dlc_not_in_ffpfsc" (an .ffpfsc, which takes no DLC, of a game that had some). A Plan with Replace is one
// the user accepted to replace: not going on with it is a matter of dropping the plan.
type Plan struct {
	Item Item
	Out  string
	// Tmp is where the new one is made, <Out>.maxpack-tmp, hidden on Windows: only once it is
	// verified does it take the name Out (or, with Replace, the place of the old one)
	Tmp      string
	Replace  []string // what exists in the way, and goes when the new one is done and checked
	Warnings []string
	Block    string
	Args     []string // the arguments of the engine, without the ones for the progress
	// Need is the most the game may take on the drive it is written to (or repaired on), which the
	// space of a queue adds up: its original size (the game's, not what its image takes), and for an
	// .exfat the room of the image beyond it (exfatRoom), with its repair data when it gets some
	Need uint64
	// KeepOriginal keeps the original of this game whatever Options.Originals says: a game added
	// to a queue that runs, whose original the user said to keep
	KeepOriginal bool
	// ReplaceIf, for a game the watched folder brought again: what is in the way is replaced only while it is
	// still the .p5z the watched folder made of it, of this size and date (see watched.go)
	ReplaceIf *Fingerprint `json:",omitempty"`
	// HandedSig, for such a game: what it was (its signature) when the watched folder handed it over: when its turn
	// comes it must still be so, else it is not made again now (it comes again, as it is then)
	HandedSig string `json:",omitempty"`
	// WatchSkip, for a game the watched folder brought with something in its way that it does not make again:
	// why, as the detail of its row ("watch_exists", "watch_other_version: <there> <dump>", "watch_older_version:
	// <there> <dump>", "watch_dates_only", "watch_redo_limit")
	WatchSkip string `json:",omitempty"`
	// Mode is the mode this game runs with, set by PlanTo for a Convert queue (ModePerRow), whose games each run by
	// their own pair, with the options of it (OptionsFor, Ruling 4); "" runs with the queue's
	Mode Mode `json:",omitempty"`
}

// Fingerprint is a file as its size and date tell it.
type Fingerprint struct {
	Size, Mtime int64
}

// Matches tells whether the file at path is still so.
func (f Fingerprint) Matches(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() == f.Size && info.ModTime().UnixNano() == f.Mtime
}

// FS is what the plans ask of the drives, so the tests can put their own.
type FS interface {
	Free(path string) (uint64, error)
	Type(path string) (string, error)
	Root(path string) string
}

type systemFS struct{}

func (systemFS) Free(path string) (uint64, error) { return system.FreeSpace(path) }
func (systemFS) Type(path string) (string, error) { return system.FilesystemType(path) }
func (systemFS) Root(path string) string          { return system.VolumeRoot(path) }

// SystemFS asks the operating system.
func SystemFS() FS { return systemFS{} }

// Describe reads what the engine says of a game and gives it as an Item (the icon is left
// for who shows it).
func Describe(engine, path string) (Item, error) {
	info, err := core.Info(engine, path)
	if err != nil {
		return Item{}, err
	}
	return FromInfo(path, info), nil
}

// FromInfo is the Item of the game at path from what `info --json` says of it.
func FromInfo(path string, info map[string]any) Item {
	text := func(key string) string { s, _ := info[key].(string); return s }
	number := func(key string) uint64 { n, _ := info[key].(float64); return uint64(n) }
	flag := func(key string) bool { b, _ := info[key].(bool); return b }
	it := Item{
		Path: path, TitleID: text("title_id"), Name: text("name"), Version: text("version"),
		Kind: text("kind"), Inner: text("inner"), Compressed: flag("compressed"), OriginalSize: number("original_size"),
		HasZstdRuntime: flag("has_zstd_runtime"), Packed: flag("packed"), ContentID: text("content_id"),
		Packs: text("packs"), PackedLevel: int(number("packed_level")), UnpackedSize: number("unpacked_size"),
		Completeness: completenessOf(info), Content: text("content"), DLCData: flag("dlc_data"), DLC: dlcOf(info),
		Grown: uint32(number("grown")), UnusedBytes: number("unused_bytes"), Recovered: flag("recovered"),
		MaxpackImage: flag("maxpack_image"), NotStored: number("not_stored"), NotStoredForPkg: number("not_stored_for_pkg"), Files: number("files"),
	}
	if it.Name == "" {
		it.Name = baseName(path)
	}
	if IsImage(it.Kind) {
		it.ImageSize = fileSize(path)
	}
	// the engine says the content ID of every game (1.0.2 on); with one of before, a dump folder
	// has it in its param.json
	if it.ContentID == "" && it.Kind == "folder" {
		it.ContentID = paramContentID(path)
	}
	return it
}

// SizeBefore is what a game took before it was compressed, which is what the queue counts what it
// saved against: an image's file on disk (as it is now, else as it was when it was read), else the
// game itself. An image whose file is not known gives 0: nothing it saved is claimed, as no saving
// may be said that the disk did not get back. The room a game needs is still its OriginalSize.
func (it Item) SizeBefore() uint64 {
	if !IsImage(it.Kind) {
		return it.OriginalSize
	}
	if size := fileSize(it.Path); size > 0 {
		return size
	}
	return it.ImageSize
}

func isRoot(dest string, fs FS) bool { return same(fs.Root(dest), dest) }

// consoleOut is where a game for the console goes: <root>/homebrew/<ID> in the root of a drive,
// else <dest>/<ID>.
func consoleOut(it Item, o Options, fs FS) string {
	if isRoot(o.Dest, fs) {
		return filepath.Join(o.Dest, "homebrew", idName(it))
	}
	return filepath.Join(o.Dest, idName(it))
}

// conflicts tells whether the destination and the source are one, or one holds the other.
func conflicts(source, out string) bool {
	if same(source, out) || inside(out, source) || inside(source, out) {
		return true
	}
	a, errA := os.Stat(source)
	b, errB := os.Stat(out)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

// inTheWay tells whether something that is not an empty folder is at out.
func inTheWay(out string) bool {
	info, err := os.Stat(out)
	if err != nil {
		return false
	}
	if !info.IsDir() {
		return true
	}
	entries, err := os.ReadDir(out)
	return err != nil || len(entries) > 0
}

func level(o Options) string {
	if o.Level < 1 || o.Level > 22 {
		return "19"
	}
	return strconv.Itoa(o.Level)
}

func hasFlag(list []string, w string) bool {
	for _, x := range list {
		if x == w {
			return true
		}
	}
	return false
}

// plan is the work shared by all the plans: the destination, what is in the way, the room. made is what goes
// into what is made of a game; nil is the game itself (a game packed already, its files unpacked) and its DLC.
// A conversion (isConversion) is an image as one compressed is, made in o.Dest, or next to its source with none.
func plan(items []Item, o Options, fs FS, out func(Item) string, args func(it Item, target string) []string, made func(Item) uint64, fat32 bool) []Plan {
	plans := make([]Plan, len(items))
	committed := map[string]uint64{}
	image := writesImage(o.Mode)
	for i, it := range items {
		var size uint64
		if made != nil {
			size = made(it)
		} else {
			// what is compressed into it: the game (a game packed already, its files unpacked), and its DLC
			size = max(it.OriginalSize, it.UnpackedSize)
			if Compresses(o.Mode) {
				size += it.AddDLCSize
			}
		}
		dest := o.Dest
		if isConversion(o.Mode) && o.Dest == "" {
			dest = filepath.Dir(it.Path)
		}
		// the most the file made takes (Ruling 4): a .p5z or a folder, what goes into it; an image, that and its free
		// clusters and FAT beyond the game (exfatRoom); an .ffpfsc, the game's files as they may be stored (pfscRoom)
		file := size
		switch {
		case o.Mode == ModeFfpfsc:
			file = pfscRoom(it)
		case o.Mode == ModePkg:
			file = pkgRoom(it)
		case image:
			file = size + exfatRoom(size, it.Files)
		}
		p := Plan{Item: it, Out: out(it), Need: file}
		if takesRepair(o.Mode) && o.Repair > 0 {
			p.Need += par2.SetSize(p.Need, o.Repair)
		}
		if conflicts(it.Path, p.Out) {
			p.Block = "same_as_source"
			plans[i] = p
			continue
		}
		// every game is written apart, and takes its name only once verified
		p.Tmp = p.Out + TmpSuffix
		if inTheWay(p.Out) {
			p.Replace = []string{p.Out}
		}
		p.Args = args(it, p.Tmp)
		if fat32 {
			// the file against the cap of FAT32 (the repair data is a file of its own), with the codes of its format
			warning, block := "fat32", "fat32_too_big"
			switch {
			case o.Mode == ModePkg:
				warning, block = "fat32_pkg", "fat32_too_big_pkg"
			case ffpkgMode(o.Mode):
				warning, block = "fat32_ffpkg", "fat32_too_big_ffpkg"
			case pfsMode(o.Mode):
				warning, block = "fat32_pfs", "fat32_too_big_pfs"
			case image:
				warning, block = "fat32_exfat", "fat32_too_big_exfat"
			}
			if kind, err := fs.Type(dest); err == nil && strings.EqualFold(kind, "fat32") && file > fat32Max {
				p.Warnings = append(p.Warnings, warning)
				switch {
				case !o.ContinueFat32:
					p.Block = block
				case !image:
					// the engine stops a .p5z that passes 4 GiB; it takes no such cap with --exfat or --ffpkg, where
					// the drive refuses the write past 4 GiB and the engine deletes the image
					p.Args = append(p.Args, "--max-file-size", strconv.FormatUint(fat32Max, 10))
				}
			}
		}
		if p.Block == "" {
			root := fs.Root(dest)
			if free, err := fs.Free(dest); err == nil {
				left := uint64(0)
				if free > committed[root] {
					left = free - committed[root]
				}
				switch {
				case p.Need > left && len(p.Replace) > 0:
					p.Block = "no_space"
				case p.Need > left:
					p.Warnings = append(p.Warnings, "may_not_fit")
				}
			}
			if p.Block == "" {
				committed[root] += p.Need
			}
		}
		plans[i] = p
	}
	// two games to the same place: the second would meet the first
	for i := range plans {
		for j := range plans {
			if i != j && same(plans[i].Out, plans[j].Out) && !hasFlag(plans[i].Warnings, "duplicate_target") {
				plans[i].Warnings = append(plans[i].Warnings, "duplicate_target")
			}
		}
	}
	return plans
}

// PlanCompress plans the compression of games to .exfat, to .ffpkg, to .ffpfs, to .ffpfsc, to .pkg, to .p5z or to
// folders (o.Mode). An .ffpfsc and a .pkg hold the game's own files only (Ruling 3): no level, packs, runtime nor DLC,
// whose leaving out its plan says ("dlc_not_in_ffpfsc", Ruling 11; "dlc_not_in_pkg").
func PlanCompress(items []Item, o Options, fs FS) []Plan {
	gameOnly := gameFilesOnly(o.Mode)
	out := func(it Item) string {
		if o.Mode == ModeFolder {
			return consoleOut(it, o, fs)
		}
		if image, ok := imageFormats[o.Mode]; ok {
			return filepath.Join(o.Dest, imageNameAs(it, o.NameTemplate, image.ext))
		}
		return filepath.Join(o.Dest, P5zNameAs(it, o.NameTemplate))
	}
	args := func(it Item, target string) []string {
		kind := "--p5z"
		if o.Mode == ModeFolder {
			kind = "--folder"
		} else if image, ok := imageFormats[o.Mode]; ok {
			kind = image.flag
		}
		a := []string{"pack", it.Path, "-o", target, kind}
		if !gameOnly {
			a = append(a, "--level", level(o))
			if it.PackedZstd() && o.KeepPacks {
				a = append(a, "--keep-packs")
			}
			// its DLC inside it, in the order given (addcont0/, addcont1/...)
			for _, dlc := range it.AddDLC {
				a = append(a, "--dlc", dlc)
			}
		}
		if o.Threads > 0 {
			a = append(a, "--threads", strconv.Itoa(o.Threads))
		}
		a = append(a, core.PasscodeArgs()...)
		// a game packed already loses the runtime the other tool gave it
		if !gameOnly && (!it.HasZstdRuntime || it.PackedAlready()) && o.Runtime != "" {
			a = append(a, "--runtime", o.Runtime)
		}
		if !o.KeepLeftovers {
			a = append(a, "--leave-out-leftovers")
		}
		return a
	}
	plans := plan(items, o, fs, out, args, nil, o.Mode == ModeP5z || writesImage(o.Mode))
	for i := range plans {
		// a folder and an image play with the runtime in their fakelib/; a .p5z is given ampr-emu-ng
		// by MaxPack for the console when it plays it, so it never needs one, nor an .ffpfsc, which holds no fakelib/
		if (o.Mode == ModeFolder || writesImage(o.Mode) && !gameOnly) && (!plans[i].Item.HasZstdRuntime || plans[i].Item.PackedAlready()) && o.Runtime == "" {
			plans[i].Warnings = append(plans[i].Warnings, "needs_runtime")
		}
		// an .ffpfsc takes no DLC: they stay out of it, and of what it is said to hold
		if gameOnly && len(plans[i].Item.AddDLC) > 0 {
			plans[i].Item.AddDLC, plans[i].Item.AddDLCSize = nil, 0
			plans[i].Warnings = append(plans[i].Warnings, dlcNotIn(o.Mode))
		}
		// the installer of the PS5 refuses a .p5z with no TITLE_ID
		if o.Mode == ModeP5z && plans[i].Item.TitleID == "" && plans[i].Block == "" {
			plans[i].Warnings = append(plans[i].Warnings, "no_title_id")
		}
	}
	return plans
}

// maxpackImage tells whether it is an image MaxPack made (Ruling 6), with the maxpack.sums the engine read: an .exfat;
// a .ffpkg, an .ffpfs or an .ffpfsc when the engine writes that format (else such an image is always another tool's).
func maxpackImage(it Item) bool {
	return it.MaxpackImage && (it.Kind == "exfat" || it.Kind == "ufs2" && CanFfpkg() || it.Kind == "pfs" && CanFfpfs() ||
		it.Kind == "pfsc" && CanFfpfsc())
}

// namedImage tells whether an image has the extension of its kind (Ruling 6): an exFAT one named .exfat, a UFS2 one
// named .ffpkg, a PFS one named .ffpfs and a PFS container named .ffpfsc.
func namedImage(it Item) bool {
	return it.Kind == "exfat" && IsExfatName(it.Path) || it.Kind == "ufs2" && IsFfpkgName(it.Path) ||
		it.Kind == "pfs" && IsFfpfsName(it.Path) || it.Kind == "pfsc" && IsFfpfscName(it.Path)
}

// notMaxpack tells whether it is an image (an .exfat, a .ffpkg, an .ffpfs or an .ffpfsc) MaxPack did not make: with no
// maxpack.sums, there is nothing to verify it against, nor to unpack it to its original dump with.
func notMaxpack(it Item) bool {
	return (it.Kind == "exfat" || it.Kind == "ufs2" || it.Kind == "pfs" || it.Kind == "pfsc") && !maxpackImage(it)
}

// wholeDumpPkg tells whether every file a package needs can be had from it (W9): as wholeDump, but a MaxPack image
// need only keep the files a package needs (NotStoredForPkg), which are fewer than the ones a dump has.
func wholeDumpPkg(it Item) bool { return it.Kind == "p5z" || !maxpackImage(it) || it.NotStoredForPkg == 0 }

// wholeDump tells whether every file of its dump can be had from it (Ruling 13), as an .ffpfsc needs: a .p5z keeps
// every one, another tool's image is read as it is, and an image MaxPack made keeps every one unless it replaced some
// (NotStored), which the engine refuses ("not_whole").
func wholeDump(it Item) bool { return it.Kind == "p5z" || !maxpackImage(it) || it.NotStored == 0 }

// folderBlock is why an image makes no folder for the console (Ruling 6): an .exfat, a .ffpkg and an .ffpfs are the
// folder for the console already, and an .ffpfsc holds the game's own files (the engine refuses unpack --folder of it).
var folderBlock = map[string]string{"exfat": "exfat_is_folder", "ufs2": "ffpkg_is_folder", "pfs": "ffpfs_is_folder",
	"pfsc": "ffpfsc_to_folder"}

// PlanDecompress plans the unpacking of .p5z files: the original dump (ModeOriginal) or a
// folder for the console (ModeConsole). A MaxPack image (.exfat, .ffpkg, .ffpfs, .ffpfsc) goes to its original dump
// only, less the files of it the image does not keep (the run says how many): it makes no folder for the console
// (folderBlock), and one of another tool is never unpacked ("not_maxpack").
func PlanDecompress(items []Item, o Options, fs FS) []Plan {
	out := func(it Item) string {
		if o.Mode == ModeConsole {
			return consoleOut(it, o, fs)
		}
		return filepath.Join(o.Dest, folderName(it, o.NameTemplate))
	}
	args := func(it Item, target string) []string {
		kind := "--original"
		if o.Mode == ModeConsole {
			kind = "--folder"
		}
		a := []string{"unpack", it.Path, kind, "-o", target}
		if o.Threads > 0 {
			a = append(a, "--threads", strconv.Itoa(o.Threads))
		}
		return a
	}
	// the ones that cannot go are left out of the plan, so the room they would take counts for none
	plans := make([]Plan, len(items))
	var going []Item
	var at []int
	for i, it := range items {
		switch {
		case o.Mode == ModeConsole && folderBlock[it.Kind] != "":
			plans[i] = Plan{Item: it, Block: folderBlock[it.Kind]}
		case notMaxpack(it):
			plans[i] = Plan{Item: it, Block: "not_maxpack"}
		default:
			going, at = append(going, it), append(at, i)
		}
	}
	for n, p := range plan(going, o, fs, out, args, nil, false) {
		plans[at[n]] = p
	}
	return plans
}

// PlanVerify plans the checking of .p5z files, folders and the MaxPack images (.exfat, .ffpkg, .ffpfs, .ffpfsc);
// nothing is written. An image of another tool has no maxpack.sums to be verified against: it is blocked
// ("not_maxpack"), and the engine never runs.
func PlanVerify(items []Item) []Plan {
	plans := make([]Plan, len(items))
	for i, it := range items {
		if notMaxpack(it) {
			plans[i] = Plan{Item: it, Block: "not_maxpack"}
			continue
		}
		plans[i] = Plan{Item: it, Args: []string{"verify", it.Path}}
	}
	return plans
}
