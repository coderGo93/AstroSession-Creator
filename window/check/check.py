"""Uses the real window with fake photos, as a person would, and checks the files.

check.py <program built with the tags "window windowtest production"> <folder for the reports>
"""
import datetime, math, os, pathlib, random, shutil, struct, subprocess, sys, tempfile, time

program, reports = os.path.abspath(sys.argv[1]), pathlib.Path(sys.argv[2]).absolute()
shutil.rmtree(reports, ignore_errors=True)
reports.mkdir(parents=True)
shutil.copy(pathlib.Path(__file__).with_name("drive.js"), reports / "drive.js")
home = pathlib.Path(tempfile.mkdtemp(prefix="astro check "))  # a space, as in many real paths
# On GitHub the reports may be in another drive: then the photos are copied and verified.
drive = reports.parent / (home.name + " drive")
photos = home / "Photos & more"
night = datetime.datetime.combine(datetime.date.today() - datetime.timedelta(days=2), datetime.time())


def sky(seed):
    """A noisy sky, with the same stars in all the photos of an object."""
    some, stars = random.Random(seed), random.Random(seed.split("_")[0])
    pixels = [some.randint(900, 1100) - 32768 for _ in range(600 * 400)]
    for _ in range(40):
        x, y, light = stars.randint(20, 570), stars.randint(20, 370), stars.randint(8000, 50000)
        for i in range(169):
            dx, dy = i % 13 - 6, i // 13 - 6
            at = (y + dy) * 600 + x + dx
            pixels[at] = min(pixels[at] + int(light * math.exp(-(dx * dx + dy * dy) / 8)), 32767)
    return struct.pack(f">{len(pixels)}h", *pixels)


def photo(path, kind, name, hour, seconds, program="N.I.N.A. 3.1.2.9001 (x64)", camera="ZWO ASI2600MC Pro"):
    cards = ["SIMPLE  =                    T", "BITPIX  = 16", "NAXIS   = 2", "NAXIS1  = 600", "NAXIS2  = 400", "BZERO   = 32768", "BAYERPAT= 'RGGB'", f"IMAGETYP= '{kind}'", f"OBJECT  = '{name}'", "FILTER  = 'Triband'",
             f"EXPTIME = {seconds}", "GAIN    = 100", f"INSTRUME= '{camera}'", f"CREATOR = '{program}'",
             f"DATE-LOC= '{night + datetime.timedelta(hours=hour):%Y-%m-%dT%H:%M:%S}.1234567'", "END"]
    file = photos / path
    file.parent.mkdir(parents=True, exist_ok=True)
    file.write_bytes("".join(c.ljust(80) for c in cards).ljust(2880).encode() + sky(path))


for i in range(3):
    photo(f"LIGHT/m101_{i}.fits", "LIGHT", "M 101", 22 + i / 10, 180)
for i in range(2):
    photo(f"LIGHT/whale_{i}.fits", "LIGHT", "Wale Galaxy", 24 + i / 10, 300)
photo("FLAT/flat.fits", "FLAT", "", 31, 1.2)
photo("BIAS/bias.fits", "BIAS", "", 32, 0.001)
photo("M 31_sub/Light_M 31_10.0s.fit", "Light", "M 31", 26, 10, "ZWO Seestar S50", "Seestar S50")
# A video as SharpCap writes it: its header has the camera and the local time.
ticks = int((night + datetime.timedelta(hours=25) - datetime.datetime(1, 1, 1)).total_seconds()) * 10**7
ser = photos / "Jupiter" / "01_00_00.ser"
ser.parent.mkdir()
ser.write_bytes(struct.pack("<14s7i40s40s40s2q", b"LUCAM-RECORDER", 0, 8, 0, 64, 48, 8, 2, b"", b"ZWO ASI585MC Pro", b"", ticks, 0) + bytes(64 * 48 * 2))
ser.with_suffix(".CameraSettings.txt").write_text("[ZWO ASI585MC Pro]\nGain=252\n")
(drive / "AstroPhotography").mkdir(parents=True)
nina = home / "Local" / "NINA"
(nina / "Logs").mkdir(parents=True)
(nina / "Logs" / f"{night:%Y%m%d}-203000-3.1.2.9001.log").write_text("log")
(nina / "AutoFocus").mkdir()
focus = nina / "AutoFocus" / f"{night:%Y-%m-%d}--22-02-00--id.json"
focus.write_text('{"Filter": "L", "CalculatedFocusPoint": {"Position": 5, "Value": 2.31}}')
guide = home / "Documents" / "PHD2" / f"PHD2_GuideLog_{night:%Y-%m-%d}_220000.txt"
guide.parent.mkdir(parents=True)
guide.write_text(f"PHD2 version 2.6.13, Log version 2.5. Log enabled at {night:%Y-%m-%d} 22:00:00\n\nGuiding Begins at {night:%Y-%m-%d} 22:00:00\nPixel scale = 2.00 arc-sec/px\nEquipment Profile = EdgeHD\n"
                 "RA Guide Speed = Unknown, Last Cal Issue = Rates, Timestamp = Unknown\n" + "".join(f'{i},{i * 2}.0,"Mount",0,0,0.3,0.4,0,0,0,,0,,,,326,12.35,0\n' for i in range(200)))
(nina / "Profiles").mkdir()
(nina / "Profiles" / "a.profile").write_text(
    '<Profile xmlns="http://schemas.datacontract.org/2004/07/NINA.Profile"><ImageFileSettings><FilePath>'
    + str(photos).replace("&", "&amp;") + f"</FilePath></ImageFileSettings><LastUsed>{night:%Y-%m-%dT%H:%M:%S}</LastUsed><Name>EdgeHD8_f10</Name>"
    "<TelescopeSettings><FocalLength>2032</FocalLength><FocalRatio>7</FocalRatio></TelescopeSettings></Profile>", "utf-8")
content = {p.name: p.read_bytes() for p in photos.rglob("*") if p.is_file()}
spare = home / "Second"
spare.mkdir()

env = dict(os.environ, HOME=str(home), APPDATA=str(home / "Roaming"), LOCALAPPDATA=str(home / "Local"), OneDrive=str(home), ASTRO_DRIVE=str(reports), ASTRO_PHOTOS=str(spare))
window = subprocess.Popen([program, str(drive)], env=env)
try:
    closed = window.wait(90) is not None
except subprocess.TimeoutExpired:
    closed = False
    window.kill()

log = (reports / "log.txt").read_text("utf-8") if (reports / "log.txt").exists() else "the page did not run"
sys.stdout.reconfigure(encoding="utf-8")  # the console of Windows has no arrows
print(log)
arrived = sorted(p for p in drive.rglob("*") if p.suffix in (".fits", ".log"))
for p in arrived:
    print(" ", p.relative_to(drive))
problems = []
if not closed:
    problems.append("the window did not finish")
if "FINISHED" not in log:
    problems.append("the steps were not completed")
if left := [p for p in photos.rglob("*") if p.is_file()]:
    problems.append(f"left in the source: {left}")
if len(arrived) != 3 + 2 + 2 + 2 + 1:  # lights, the flat and the log in both objects, and the bias
    problems.append(f"{len(arrived)} files arrived")
video = drive / "AstroPhotography/SharpCap/ASI585MC Pro/Videos/Jupiter" / f"{night:%Y}" / night.strftime("%B") / f"{night:%d}"
for name in ("01_00_00.ser", "01_00_00.CameraSettings.txt"):
    if not (video / name).exists() or (video / name).read_bytes() != content[name]:
        problems.append(f"the video is not in its place: {name}")
for name in (f"NINA/ASI2600MC Pro/Bias/{night + datetime.timedelta(days=1):%-d %b %Y}/bias.fits" if sys.platform != "win32" else f"NINA/ASI2600MC Pro/Bias/{night + datetime.timedelta(days=1):%#d %b %Y}/bias.fits", "Seestar/Subs/M 31_sub/Light_M 31_10.0s.fit"):
    if not (drive / "AstroPhotography" / name).exists():
        problems.append(f"it is not in its place: {name}")
for log_file in (focus, guide):  # the programs still use them
    if not log_file.exists() or len(list(drive.rglob(log_file.name))) != 2:
        problems.append(f"not copied with both objects, or gone: {log_file.name}")
if not list(drive.glob("AstroPhotography/NINA settings/*/a.profile")):
    problems.append("the settings of N.I.N.A. were not copied")
if "ok: the second copy is ready" in log:
    library, second = drive / "AstroPhotography", spare / "AstroSession backup"
    for p in library.rglob("*"):
        if p.is_file() and not p.name.startswith((".", "AstroSession check")) and (not (second / p.relative_to(library)).exists() or (second / p.relative_to(library)).read_bytes() != p.read_bytes()):
            problems.append(f"not in the second copy: {p.relative_to(library)}")
    if "ok: the second copy is good" not in log:
        problems.append("the second copy was not checked")
elif "ok: the same drive is refused" not in log or sys.platform == "win32":
    problems.append("the second copy was not made")
problems += [f"different: {p}" for p in arrived if p.suffix == ".fits" and p.read_bytes() != content[p.name]]
shutil.rmtree(home, ignore_errors=True)
shutil.rmtree(drive, ignore_errors=True)
sys.exit("\n".join(problems) or 0)
