#!/usr/bin/env python3
"""Builds objects.tsv from OpenNGC and Stellarium:

    build.py NGC.csv addendum.csv catalog.txt names.dat > objects.tsv

Columns: designations and common names, each separated by "|".
"""
import csv
import re
import sys

# Only catalogs that someone would type; the rest (2MASX, IRAS...) are dropped.
KEEP = re.compile(r"^(C|UGC|PGC|LBN|LDN|SH 2-|Mel|Cl|B)\s*0*(\d+)$")
# Common names missing in OpenNGC.
EXTRA = {
    "NGC5457": ["Pinwheel Galaxy"],
    "NGC281": ["Pacman Nebula"],
    "IC1805": ["Heart Nebula"],
    "IC1848": ["Soul Nebula"],
    "IC1396": ["Elephant's Trunk Nebula"],
    "IC443": ["Jellyfish Nebula"],
    "IC405": ["Flaming Star Nebula"],
    "IC410": ["Tadpoles Nebula"],
    "IC2118": ["Witch Head Nebula"],
    "IC5070": ["Pelican Nebula"],
    "IC5146": ["Cocoon Nebula"],
    "NGC2237": ["Rosette Nebula"],
    "NGC2359": ["Thor's Helmet"],
    "NGC3628": ["Hamburger Galaxy"],
    "NGC6960": ["Western Veil Nebula"],
    "NGC7380": ["Wizard Nebula"],
}


def designation(prefix, number):
    return f"{'Cr' if prefix == 'Cl' else prefix}{number.lstrip('0')}"


def own_name(name):
    m = re.match(r"^([A-Za-z]+)0*(\d+)(.*)$", name)
    return m.group(1) + m.group(2) + m.group(3) if m else name


objects, duplicates = {}, []
*openngc, stellarium, stellarium_names = sys.argv[1:]
for path in openngc:
    with open(path, encoding="utf-8", newline="") as f:
        for row in csv.DictReader(f, delimiter=";"):
            cross = [
                designation(prefix, n.strip())
                for prefix in ("M", "NGC", "IC")
                for n in (row[prefix] or "").split(",")
                if re.fullmatch(r"\s*\d+\s*", n)
            ]
            name = own_name(row["Name"])
            if name == "M102":  # disputed: M101 or NGC 5866
                continue
            if row["Type"] == "Dup":
                duplicates.append((name, cross))
                continue
            ids = cross[:]
            for i in (row["Identifiers"] or "").split(","):
                if m := KEEP.match(i.strip()):
                    ids.append(designation(m.group(1).replace("SH 2-", "Sh2-"), m.group(2)))
            common = list(dict.fromkeys(EXTRA.get(name, []) + [c.strip() for c in (row["Common names"] or "").split(",") if c.strip()]))
            messier = [i for i in ids if re.fullmatch(r"M\d+", i)]
            objects[name] = (list(dict.fromkeys(messier + [name] + ids)), common)

by_id = {i: ids for ids, _ in objects.values() for i in ids}
for name, cross in duplicates:
    target = next((by_id[c] for c in cross if c in by_id), None)
    if target is not None and name not in target:
        target.append(name)

# Stellarium adds the catalogs of nebulae and many common names. Columns are
# numbered as in the header of catalog.txt.
COLUMNS = [
    (19, "M"), (17, "NGC"), (18, "IC"), (20, "C"), (22, "Sh2-"), (21, "B"), (23, "vdB"), (25, "LDN"),
    (26, "LBN"), (24, "RCW"), (31, "Ced"), (32, "Arp"), (28, "Mel"), (27, "Cr"), (38, "HCG"), (37, "Abell"),
    (30, "UGC"), (29, "PGC"),
]
NAME_PREFIX = {"SH2": "Sh2-", "VDB": "vdB", "CED": "Ced", "ARP": "Arp", "MEL": "Mel", "CR": "Cr", "ACO": "Abell"}
SAME_OBJECT = ("M", "NGC", "IC", "C", "Sh2-", "B")  # numbers that identify one object

names = {}
with open(stellarium_names, encoding="utf-8") as f:
    for line in f:
        if m := re.match(r'^(.{5})(.{15,16}?)\s*_\("([^"]+)"\)', line):
            prefix, number, name = m.group(1).strip(), m.group(2).strip(), m.group(3)
            # Without a prefix, the number is the row of catalog.txt.
            names.setdefault((NAME_PREFIX.get(prefix, prefix), number.lstrip("0")), []).append(name)

by_id = {i: key for key, (ids, _) in objects.items() for i in ids}
with open(stellarium, encoding="utf-8") as f:
    for line in f:
        if line.startswith("#"):
            continue
        row = [""] + [c.strip() for c in line.rstrip("\n").split("\t")]
        ids, common = [], names.get(("", row[1]), [])[:]
        for column, prefix in COLUMNS:
            number = row[column].lstrip("0")
            if number:
                ids.append(prefix + number)
                common += names.get((prefix, number), [])
        for column, prefix in ((34, "PK"), (35, "PNG"), (36, "SNRG")):
            common += names.get((prefix, row[column].lstrip("0")), []) if row[column] else []
            if row[column] and not ids and common:
                ids.append(prefix + row[column])
        if not ids and common:
            ids.append(common[0])
        if not ids or (not common and all(i.startswith("PGC") for i in ids)):
            continue
        key = next((by_id[i] for i in ids if i in by_id and i.startswith(SAME_OBJECT)), None)
        if key is None and not any(i.startswith(SAME_OBJECT) for i in ids):
            # A UGC number can be a pair, so it only identifies rows without others.
            key = next((by_id[i] for i in ids if i in by_id and i.startswith("UGC")), None)
        if key is None:
            key = ids[0]
            objects.setdefault(key, ([], []))
        for target, new in zip(objects[key], (ids, common)):
            target.extend(n for n in dict.fromkeys(new) if n not in target)
        for i in ids:
            by_id.setdefault(i, key)

for ids, common in objects.values():
    print("|".join(ids) + "\t" + "|".join(common))
