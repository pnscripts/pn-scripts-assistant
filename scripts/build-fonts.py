#!/usr/bin/env python3
"""Cut a variable font from github.com/google/fonts to what the interface uses.

    python3 -I scripts/build-fonts.py SOURCE.ttf OUT.woff2 AXES

AXES pins or limits the font's axes, e.g. "opsz=14,wght=300:800" (Inter),
"wght=500:800" (Manrope), "wght=400:700" (JetBrains Mono). Keeps Latin,
Cyrillic, the punctuation and signs the pages print, and every OpenType
feature (Bulgarian letter forms included). Needs fonttools and brotli.
The sources, their SHA-256 and the outputs are in THIRD-PARTY-NOTICES.md.
"""
import sys, os
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont
from fontTools import subset
src, out, axes = sys.argv[1], sys.argv[2], sys.argv[3]
f = TTFont(src)
lim = {}
for a in axes.split(','):
    k, v = a.split('=')
    lim[k] = tuple(float(x) for x in v.split(':')) if ':' in v else float(v)
f = instantiateVariableFont(f, lim)
import io; b=io.BytesIO(); f.save(b); b.seek(0); f=TTFont(b)
uni = "U+0020-007E,U+00A0-017F,U+0400-045F,U+0490-0491,U+2010-2027,U+2030-203A,U+20AC,U+2116,U+2122,U+2190-2193,U+2212,U+2713,U+2715,U+2026,U+00B7"
opts = subset.Options(); opts.flavor='woff2'; opts.layout_features=['*']; opts.name_IDs=['*']; opts.name_languages=['*']; opts.notdef_outline=True; opts.glyph_names=False
s = subset.Subsetter(opts); s.populate(unicodes=subset.parse_unicodes(uni)); s.subset(f)
subset.save_font(f, out, opts)
cm = f.getBestCmap()
miss = [hex(c) for c in list(range(0x410,0x450))+[0x201E,0x201C,0x20AC] if c not in cm]
print(out, os.path.getsize(out), 'axes', [ (a.axisTag,a.minValue,a.maxValue) for a in f['fvar'].axes] if 'fvar' in f else None, 'missing', miss)
