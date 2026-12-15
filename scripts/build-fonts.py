#!/usr/bin/env python3
"""Cut a variable font from github.com/google/fonts to what the interface uses.

    python3 -I scripts/build-fonts.py SOURCE.ttf OUT.woff2 AXES [drop=FEATURE,...]

AXES pins or limits the font's axes, e.g. "opsz=14,wght=300:800" (Inter),
"wght=500:800" (Manrope), "wght=400:700" (JetBrains Mono). Keeps Latin,
Cyrillic, the punctuation and signs the pages print, and every OpenType
feature except those named after drop= (Manrope: drop=locl, so its
Bulgarian letter forms do not replace the common Cyrillic ones the boards
show). Needs fonttools and brotli.
The sources, their SHA-256 and the outputs are in THIRD-PARTY-NOTICES.md.
"""
import io
import os
import sys

from fontTools import subset
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont

# Latin, Cyrillic, and the punctuation and signs the pages print.
UNICODES = ("U+0020-007E,U+00A0-017F,U+0400-045F,U+0490-0491,U+2010-2027,U+2030-203A,"
            "U+20AC,U+2116,U+2122,U+2190-2193,U+2212,U+2713,U+2715,U+2026,U+00B7")

src, out, axes = sys.argv[1], sys.argv[2], sys.argv[3]
drop = set(sys.argv[4][len("drop="):].split(",")) if len(sys.argv) > 4 and sys.argv[4].startswith("drop=") else set()

font = TTFont(src)
limits = {}
for axis in axes.split(","):
    tag, value = axis.split("=")
    limits[tag] = tuple(float(x) for x in value.split(":")) if ":" in value else float(value)

# Instanced, then read again: the subsetter needs the instanced tables loaded
# from a file, not the ones the instancer left in memory.
font = instantiateVariableFont(font, limits)
buf = io.BytesIO()
font.save(buf)
buf.seek(0)
font = TTFont(buf)

features = {r.FeatureTag for t in ("GSUB", "GPOS") if t in font for r in font[t].table.FeatureList.FeatureRecord}

opts = subset.Options()
opts.flavor = "woff2"
opts.layout_features = sorted(features - drop) if drop else ["*"]
opts.name_IDs = ["*"]
opts.name_languages = ["*"]
opts.notdef_outline = True
opts.glyph_names = False

subsetter = subset.Subsetter(opts)
subsetter.populate(unicodes=subset.parse_unicodes(UNICODES))
subsetter.subset(font)
subset.save_font(font, out, opts)

cmap = font.getBestCmap()
missing = [hex(c) for c in list(range(0x410, 0x450)) + [0x201E, 0x201C, 0x20AC] if c not in cmap]
print(out, os.path.getsize(out), "axes", [(a.axisTag, a.minValue, a.maxValue) for a in font["fvar"].axes], "missing", missing)
