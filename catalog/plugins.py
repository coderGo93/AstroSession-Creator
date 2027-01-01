"""Writes the dates of catalog/plugins.tsv again, from the official list of N.I.N.A.

plugins.py <clone of https://github.com/isbeorn/nina.plugin.manifests>

The words of each plugin are written by hand. A new one is added at the end
without them, and the program says nothing of it until it has them.
"""
import json, pathlib, subprocess, sys

repo, table = pathlib.Path(sys.argv[1]), pathlib.Path(__file__).with_name("plugins.tsv")
log = subprocess.run(["git", "-c", "core.quotePath=false", "log", "--format=@%cs", "--name-only", "--diff-filter=AMR", "--", "manifests"],
                     cwd=repo, capture_output=True, text=True, encoding="utf-8", check=True).stdout
changed, day = {}, ""
for line in log.splitlines():
    if line.startswith("@"):
        day = line[1:]
    elif line:
        changed.setdefault(line.strip('"'), day)
dates = {}
for file in (repo / "manifests").rglob("*.json"):
    name = " ".join(json.loads(file.read_text("utf-8-sig"))["Name"].split())
    dates[name] = max(dates.get(name, ""), changed.get(file.relative_to(repo).as_posix(), ""))
head, *rows = [line.split("\t") for line in table.read_text("utf-8").splitlines()]
head[0] = "# N.I.N.A. plugins on " + log[1:11]
for row in rows:
    row[1] = dates.pop(row[0], row[1])
rows += [[name, day, "", "", ""] for name, day in sorted(dates.items())]
table.write_text("\n".join("\t".join(r) for r in [head, *rows]) + "\n", "utf-8")
print(len(rows), "plugins;", "without words:", [r[0] for r in rows if not r[4]], "without date:", [r[0] for r in rows if not r[1]])
