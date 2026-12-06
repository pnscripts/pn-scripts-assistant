---
name: image-export-for-web-and-print
description: Export photos and designs correctly for the web, social media or a print shop - pixel size versus print size and PPI/DPI, choice of JPEG, PNG, WebP, AVIF, TIFF or PDF, quality and compression, sRGB versus CMYK and printer profiles, bleed and safe margin, removing metadata and location before sharing, naming and batch export. Use when the user asks "what size should I export", "why is my print blurry", "which format for my website", "the print shop wants 300 dpi with bleed", or needs to send images to a client or printer.
---

# Image export for web and print

Ask first where the image will end up: a web page, a social post, an email, a home printer or a professional print shop. The right settings follow from that answer, not from habit.

## Steps
1. **Find the target size.**
   - Web: the largest width it is displayed at, times 2 for high-density screens (a 1200 px wide hero becomes a 2400 px export). Check the platform's current recommended sizes for social posts, they change.
   - Print: pixels = print size in inches x PPI. Use about 300 PPI for photos and flyers viewed close up, less for posters seen from a distance. Example: an A5 flyer (148 x 210 mm, about 5.83 x 8.27 in) at 300 PPI needs about 1748 x 2480 px, plus bleed.
   - The DPI number in the file alone changes nothing; only the pixel count matters. Never upscale a small image and call it print-ready.
2. **Pick the format.**
   - JPEG: photos on the web and in email. Quality 75 to 85 is usually enough; avoid saving the same JPEG again and again.
   - PNG: logos, screenshots, flat graphics, anything needing transparency. Large for photos.
   - WebP or AVIF: smaller files for websites; keep a JPEG fallback if the audience may use old software.
   - TIFF: lossless master or when a print shop asks for it.
   - PDF (often PDF/X): print layouts with text and vectors; keep text as vectors or embed fonts.
3. **Set the colour space.**
   - Web and screens: convert to sRGB and embed the profile, otherwise colours may look dull or shifted.
   - Print: ask the print shop which CMYK profile, total ink limit and file type they want, and use their specs. Do not guess a profile. Bright RGB greens and blues may print duller; warn the user and suggest a proof.
4. **Add bleed and a safe margin for print.** Extend the background beyond the trim line by the bleed the printer asks for (often around 3 mm, confirm it). Keep text and logos inside a safe margin away from the trim. Export with crop marks only if requested.
5. **Clean the metadata.** Before sharing publicly, remove GPS location, camera serial, author and editing history unless the user wants them kept. Keep copyright and contact fields if the user wants credit.
6. **Name and batch.** Use clear, lowercase names without spaces: `product-mug-front-1200w.webp`, `flyer-a5-print-cmyk.pdf`. Use the editor's batch or export presets for many sizes at once, and keep the original master untouched.
7. **Check the result.** Open the exported file at 100 % for artefacts, check file size, confirm the profile and pixel size, and for print request a proof or a test print.

## Quick reference
| Use | Size | Format | Colour |
|---|---|---|---|
| Website photo | display width x 2 | WebP/AVIF + JPEG | sRGB |
| Logo on web | vector SVG or 2x PNG | SVG/PNG | sRGB |
| Email attachment | 1600 to 2000 px long edge | JPEG 80 | sRGB |
| Flyer at a print shop | trim + bleed at ~300 PPI | PDF/X or TIFF | printer's CMYK |

## Questions to ask the print shop
- Which file type and PDF standard do you accept?
- Which colour profile and total ink limit?
- How much bleed, and do you want crop marks?
- Minimum resolution and minimum line thickness?
- Can I get a printed or digital proof before the run?

## Pitfalls
- Exporting a 72 PPI web image and setting it to 300 PPI does not add detail.
- Text close to the trim gets cut; thin lines under about 0.25 pt may disappear in print.
- Screens are backlit; prints look darker. Calibrate the monitor or order a proof.
- Removing metadata from the copy, not the archive master.
- Converting to CMYK yourself when the print shop wants RGB and handles the conversion.

## Output
Give: target pixel size and how it was calculated, format and quality, colour space and profile, bleed and safe margin for print, metadata to remove, a file naming pattern, and a short pre-send checklist.
