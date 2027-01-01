# AstroSession Creator

AstroSession Creator is a fast, standalone program written in Go that creates the folders of an astrophotography session and moves the captures into them, from N.I.N.A., ASIAIR or any other program that writes FITS. It knows the different names of each object, so the same one never ends up in two folders.

## Features
- **A Window, or the Terminal**: On macOS and Windows, drag your photos folder to the window (or click to choose it), check what it found and press one button. It follows the light or dark theme of your system. The terminal version does the same work, also on Linux.
- **The Night at a Glance**: The window shows when each object was photographed, and transfers all the objects of the night together.
- **Intelligent Naming**: A built-in catalog of thousands of objects (Messier, NGC, IC, Caldwell, Sharpless, Barnard, LDN, LBN, vdB, Arp, Abell...) knows their other names, so `C32`, `NGC 4631` and `Whale Galaxy` go to the same folder. It works offline, suggests corrections for typos, and asks SIMBAD, NED and VizieR for anything else.
- **Any Equipment**: The program, the camera and the date come from the headers of the photos, so a new camera or program needs no changes here: it only asks before creating its folders.
- **One-Folder Import**: Drag the folder with your photos. The FITS headers tell lights from flats, and only the night, object and camera of your session are used. Logs are filtered by night too.
- **Verified Move**: On the same drive files are moved instantly. To another drive they are copied, read back and compared, and only then are the originals removed. Anything that fails stays where it was, and existing files are never replaced. The computer does not go to sleep by itself meanwhile (closing the lid still does it).
- **Stand-Alone**: No Python, no `astroquery` pip modules, nothing to install. The window uses the web engine that macOS and Windows already have (on a Windows without WebView2, it offers to install it).
- **Preview First**: Shows the folders, files, sizes and warnings before doing anything. Nothing is created or moved until you confirm.
- **One Launcher for Everything**: Next to an `AstroPhotography` folder, it reads the capture program and camera from the photos and picks the folder. It asks only for what the photos do not say, and points out every new folder before creating it.
- **Mostly Enter**: It finds a connected ASIAIR drive and the photos folder and logs of N.I.N.A., remembers the folders used in each computer, and proposes the night and the object from the photos. When it finishes, it offers the next object.
- **Exposure and Flats**: The preview adds up the hours per filter, tonight and in total, and warns about filters without flats.
- **Your Whole Collection**: The Collection tab shows every object with your finished picture, its hours, nights and size. Open one to see the equipment, exposures, gain and temperature of each filter, and each night with its rejected lights and missing flats. In the terminal, type `all` when it asks for the photos. It only reads.
- **Quick Preview**: Open an object and it stacks its lights by itself: it applies the flats, aligns the stars, and improves in front of you. It shows if you have enough light before opening PixInsight, and does not replace it. It uses the filter with most hours, and is kept in your computer.
- **What to Do Next**: The collection says which objects have new nights since your last file in `Final`, the camera angle to repeat, and the nights taken at another angle, whose corners do not match.
- **How Each Night Went**: Open a night to see a graph with the stars of each photo, the guiding, the focus and the meridian flip, how many hours look good, and which photos to check before stacking and why. It compares each photo with the others of that night, and only marks them: nothing is moved or left out. The guiding comes from the PHD2 log, and the focus and the flip from the logs of ASIAIR or N.I.N.A.
- **All Your Equipment Together**: The same object photographed with ASIAIR, N.I.N.A. or a Seestar appears once, with what each one has, and the list can show only one equipment. The photos of the Seestar are in `Seestar/Subs`. Common filter names are recognized (`Ha`, `H-alpha`), but a brand is not, so use the same names in every program.
- **Checkup**: A page with what to look at before the next night, and a number on its tab when there is something. Each thing is one line, such as `Offset 30 → 50`; click it to see why and where it is changed.
  - **N.I.N.A.**: On the computer that has it, it is found by itself. All its profiles are compared with what this program reads, with your bias, with the filters of your photos and with its documentation. It is only read: N.I.N.A. keeps its profile open and saves over it, so you make the change there.
  - **Plugins**: What each installed one does, and if it is for other equipment, similar to another, or long without updates. It also names a few that could help. The dates come from the [official list](https://github.com/isbeorn/nina.plugin.manifests), as it was when the version was made.
  - **What Your Logs Say**: The logs of your last five nights are read, from ASIAIR, N.I.N.A. and PHD2. It says what failed, how many times, the time lost and where to look first: settling after a dither, plate solving, focus, lost guide star, a PHD2 calibration that PHD2 itself doubts, and the errors of N.I.N.A. A table shows the guiding and the hours of light of each night.
  - **Care**: Collimation, PHD2 calibration and darks, and desiccant, with when each is needed and the date you last did it.
  - **Your Last Night and Your Drive**: The filters without flats while there is still time to take them, and about how many nights fit in the drive.
- **Videos of Planets, the Moon and the Sun**: SER and AVI videos of ASIAIR, SharpCap and FireCapture go to `Videos/<object>/<year>/<month>/<day>`, next to `Objects`, with their settings and thumbnail. The camera and the date come from the video and the text beside it. If it does not say what it is, the window asks. The collection shows their thumbnails. Only in the window.
- **Bias and Darks**: Those that say so in their header go to `Bias/<date>` or `Darks/<date>`, next to `Objects`, or to the folder that the camera already has. Only in the window.
- **From the Seestar**: Connect it by USB, or open its `MyWorks` folder. What is not in your collection is **copied** to `Seestar/Subs`, and stays in the Seestar: delete it from its app. From any other folder it is moved, as the rest. Only in the window.
- **Second Copy of Your Photos**: In **Checkup**, choose a folder on another drive and it copies there what is missing: photos, videos, bias, darks, finished pictures and notes. Each copy is read back and compared. Nothing is deleted or replaced, so a file that changed is kept next to the older one. It never starts by itself and nothing goes to the internet. **Check the copy** reads both drives whole and compares them, and says which of the two was damaged if it was checked before. It repairs nothing, and can be stopped and continued.
- **Settings of N.I.N.A. Kept**: On the computer that has it, its profiles, sequences, templates and targets are copied to `NINA settings`, next to your photos, each time that they change. The Target Scheduler database is copied at most once a week. To go back to one, close N.I.N.A. and copy it to `%localappdata%\NINA\Profiles`.
- **Bias and Darks Reminder**: The checkup says when the bias or darks of a cooled camera are more than six months old, and when there are none with the gain and offset of your last lights (for darks, also the temperature and exposure). They are read from folders that begin with `Bias` or `Dark`, next to `Objects`. Six months is only a reminder: there is no official time.
- **Goal and Notes**: Write how many hours you want for an object and what is missing. They are saved in `AstroSession notes.json`, next to the photos. The nights can also be copied in the format that AstroBin imports.
- **Look at Any Photo**: Open a night to see its lights, rejected lights and flats, in color and stretched, without opening PixInsight. The arrows go to the next one.
- **What You Have**: It shows how many objects and nights you have when it opens, and the nights of the object you choose.
- **History**: `AstroSession history.csv`, next to your objects, records where every file came from and where it went.
- **All Your Sessions**: If an object was captured with several programs or cameras, `PixInsight/All sessions.txt` lists every night and where it is. The photos of each one stay in their own folder.
- **Mistake Checks**: It warns if the photos do not fit in the drive. Impossible or future dates are refused. If the photos are from another night or object, it tells you.
- **Light/Flat Checks**: Files whose type does not match their folder are left alone, and suspiciously short lights are questioned.
- **Safe to Repeat**: Files that are already there and identical are skipped; different files with the same name get a suffix.

## How to Use It
First [install the launcher](#recommended-open-with-a-double-click-always-up-to-date) next to your `AstroPhotography` folder.

### In the window (macOS and Windows)
1. Connect the drive with your photos and the one with your objects, and double-click the launcher.
2. If it does not know where your objects are, drag or choose your `AstroPhotography` folder. It remembers it.
3. Drag the folder with your photos, or click to choose it. It finds by itself a connected ASIAIR or Seestar, the folder set in the N.I.N.A. of that computer, the one of SharpCap on the desktop, and the last folder you used.
4. Answer its questions, if any, such as a name it does not recognize. **Leave it for later** keeps that object in the source.
5. Check the night: each number on the strip is an object of the list. Uncheck what you do not want to move, and open **Details** to see the destination folders.
6. Press **Transfer**. Nothing moves before this. Keep both drives connected until it says **Done**; it tells you with a sound if you are in another window. **Eject** closes the window and ejects the drives.

If a drive is disconnected halfway, connect it and press **Try again**: it goes on with what is missing.

**Collection** only reads. Choose an object, then a night, then a photo. Esc goes back. Everything also works without a mouse: press **?** to see the keys. The picture of each object is the newest JPG or PNG in its `Final` folder.

### In the terminal (also Linux)
Run it and follow the questions: photos, object and date. Enter accepts what it proposes, and it shows a preview before asking for confirmation. Type `all` when it asks for the photos to see your collection.

### Good to know
- Everything comes from the headers of the photos. **Unknown filter** means that the photo does not say it, as when the ASIAIR had no filter set.
- N.I.N.A. must save FITS without compression. Photos in XISF, TIFF or compressed FITS stay where they are, with a warning.
- Logs are kept by night, not by object: two objects of a night have the same one. If its name has no date, its lines are read. The focus reports of N.I.N.A. and the logs of PHD2 are copied from their own folders, and stay there.
- The originals leave the source: on the same drive they are moved, and to another drive they are removed after the copy is verified. To keep them, make your own copy first.
- If an object has several nights, add `Night` to the grouping keywords of WBPP, in PixInsight, so that each one uses its own flats. WBPP only reads the number of the folder, so it would mix `Night_21` of two months: the collection warns about it.
- On macOS, the first time it may ask for permission to use the external drive.
- Windows cannot read drives formatted for Mac (APFS or HFS+) without extra software. exFAT works on both.

## Folder Structure Output
It automatically creates the optimal storage topology for PixInsight workflows:
```
M81_M82 (Bode's & Cigar Galaxies)/
├── PixInsight/
├── Final/
└── 2026/
    └── Feb/
        └── Night_22/
            ├── Flats/
            ├── Lights/
            └── Logs/
Rejected/
└── M81_M82 (Bode's & Cigar Galaxies)/
    └── 2026/
        └── Feb/
            └── Night_22/
                ├── Lights/
                └── Flats/
```

With an `AstroPhotography` folder, each program and camera has its own objects:
```
AstroSession.command
AstroPhotography/
├── Asiair/ASI2600MC Pro/Objects/
└── NINA/ASI2600MC Pro/Objects/
```

`Night_22` is the night that ended on the morning of the 22nd. `Videos`, `Bias` and `Darks` are next to `Objects`. Non-FITS images are not imported, except those of a Seestar.

## Download & Installation
You do NOT need to install Go to use this tool!

### Recommended: open with a double click, always up to date
Put the launcher next to your `AstroPhotography` folder, such as the root of your external drive, or in the folder that holds your object folders. It downloads the right version for your computer, updates it and itself when there is a new release, and works offline after the first time. The title shows the version in use. It opens the window on macOS and Windows, and the terminal version on Linux.

**macOS / Linux**: run this once in that folder, then double-click `AstroSession.command` (on Linux, run `./AstroSession.command`):
```bash
curl -fLO https://github.com/coderGo93/AstroSession-Creator/releases/latest/download/AstroSession.command
chmod +x AstroSession.command
```

**Windows**: download `AstroSession.bat` from [Releases](https://github.com/coderGo93/AstroSession-Creator/releases), put it in that folder and double-click it.

### Manual download
1. Go to the [Releases](https://github.com/coderGo93/AstroSession-Creator/releases) page on this repository.
2. For the window, download `AstroSession_mac.zip` (macOS 12 or later, Intel and Silicon) or `AstroSession_windows_x64.exe`. For the terminal version:
   - **macOS** (`AstroSession-Creator_mac_intel` for Intel and Rosetta on Silicon Macs; `AstroSession-Creator_mac_silicon` runs natively on Silicon)
   - **Windows** (`AstroSession-Creator_windows_x64.exe`)
   - **Linux** (`AstroSession-Creator_linux_x64`)
3. Place the executable file in the root directory where you want your astrophotography objects to be generated.
4. **Mac & Linux Users Only:** Open your terminal, navigate to that folder, and grant execution permissions:
   ```bash
   chmod +x AstroSession-Creator_mac_intel
   ```
5. Run the tool from the terminal: `./AstroSession-Creator_mac_intel` (or double click it on Windows).

> **Note for macOS Users:**
> Since this open-source tool isn't signed with a paid Apple Developer certificate, macOS Gatekeeper might block it saying *"Apple could not verify [App] is free of malware"*.
> **To allow it:** Open your terminal and run `xattr -d com.apple.quarantine AstroSession-Creator_mac_intel` (for the window, `xattr -dr com.apple.quarantine AstroSession.app`), or go to **System Settings > Privacy & Security** and click **"Allow Anyway"**.

> **Avoiding the warning:** macOS only shows it for downloaded files. If you have Go installed, a binary built on your own Mac opens without it: `go build -o AstroSession-Creator .`

## Development
If you wish to modify the search algorithm or folder structures:
```bash
git clone https://github.com/coderGo93/AstroSession-Creator.git
cd AstroSession-Creator
go test ./...
go run .               # terminal
go run -tags window .  # window
window/bundle.sh dist  # macOS app, needs the Xcode command line tools
```

The program looks for the `AstroPhotography` folder from where it is: the current directory with `go run` or a relative path (`./AstroSession-Creator_mac_intel`), and its own folder with an absolute path or double click. If it finds neither that folder nor object folders, it asks for them or offers to start a new one.

*Note: Binaries are automatically generated via GitHub Actions when a `v*` tag is pushed.*

## License and credits
This project is licensed under the [GNU GPL version 3](LICENSE). Its object catalog is derived from [OpenNGC](https://github.com/mattiaverga/OpenNGC) by Mattia Verga (CC BY-SA 4.0) and from [Stellarium](https://github.com/Stellarium/stellarium) (GPL 2 or later). See [catalog/README.md](catalog/README.md). The window is made with [Wails](https://wails.io) (MIT).
