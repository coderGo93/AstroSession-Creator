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


def photo(path, kind, name, hour, seconds):
    cards = ["SIMPLE  =                    T", "BITPIX  = 16", "NAXIS   = 2", "NAXIS1  = 600", "NAXIS2  = 400", "BZERO   = 32768", "BAYERPAT= 'RGGB'", f"IMAGETYP= '{kind}'", f"OBJECT  = '{name}'", "FILTER  = 'Triband'",
             f"EXPTIME = {seconds}", "GAIN    = 100", "INSTRUME= 'ZWO ASI2600MC Pro'", "SWCREATE= 'N.I.N.A. 3.1.2.9001 (x64)'",
             f"DATE-LOC= '{night + datetime.timedelta(hours=hour):%Y-%m-%dT%H:%M:%S}.1234567'", "END"]
    file = photos / path
    file.parent.mkdir(parents=True, exist_ok=True)
    file.write_bytes("".join(c.ljust(80) for c in cards).ljust(2880).encode() + sky(path))


for i in range(3):
    photo(f"LIGHT/m101_{i}.fits", "LIGHT", "M 101", 22 + i / 10, 180)
for i in range(2):
    photo(f"LIGHT/whale_{i}.fits", "LIGHT", "Wale Galaxy", 24 + i / 10, 300)
photo("FLAT/flat.fits", "FLAT", "", 31, 1.2)
(drive / "AstroPhotography").mkdir(parents=True)
nina = home / "Local" / "NINA"
(nina / "Logs").mkdir(parents=True)
(nina / "Logs" / f"{night:%Y%m%d}-203000-3.1.2.9001.log").write_text("log")
(nina / "Profiles").mkdir()
(nina / "Profiles" / "a.profile").write_text(
    '<Profile xmlns="http://schemas.datacontract.org/2004/07/NINA.Profile"><ImageFileSettings><FilePath>'
    + str(photos).replace("&", "&amp;") + f"</FilePath></ImageFileSettings><LastUsed>{night:%Y-%m-%dT%H:%M:%S}</LastUsed><Name>EdgeHD8_f10</Name>"
    "<TelescopeSettings><FocalLength>2032</FocalLength><FocalRatio>7</FocalRatio></TelescopeSettings></Profile>", "utf-8")
content = {p.name: p.read_bytes() for p in photos.rglob("*.fits")}

env = dict(os.environ, HOME=str(home), APPDATA=str(home / "Roaming"), LOCALAPPDATA=str(home / "Local"), ASTRO_DRIVE=str(reports))
window = subprocess.Popen([program, str(drive)], env=env)
try:
    closed = window.wait(90) is not None
except subprocess.TimeoutExpired:
    closed = False
    window.kill()

log = (reports / "log.txt").read_text("utf-8") if (reports / "log.txt").exists() else "the page did not run"
print(log)
arrived = sorted(p for p in drive.rglob("*") if p.suffix in (".fits", ".log"))
for p in arrived:
    print(" ", p.relative_to(drive))
problems = []
if not closed:
    problems.append("the window did not finish")
if "FINISHED" not in log:
    problems.append("the steps were not completed")
if left := list(photos.rglob("*.fits")):
    problems.append(f"left in the source: {left}")
if len(arrived) != 3 + 2 + 2 + 2:  # lights, and the flat and the log in both objects
    problems.append(f"{len(arrived)} files arrived")
problems += [f"different: {p}" for p in arrived if p.suffix == ".fits" and p.read_bytes() != content[p.name]]
shutil.rmtree(home, ignore_errors=True)
shutil.rmtree(drive, ignore_errors=True)
sys.exit("\n".join(problems) or 0)
