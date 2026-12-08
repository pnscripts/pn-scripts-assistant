---
name: print-ready-3d-models
description: Prepare a 3D model for FDM or resin printing - units and real scale, manifold (watertight) mesh, normals, wall thickness, overhangs and supports, tolerances for parts that fit together, orientation on the bed, export to STL or 3MF and checking in the slicer, with Blender tips such as applying scale and the 3D Print Toolbox. Use when the user says "my print failed / has holes", "how do I export from Blender for printing", "the slicer says non-manifold", "the part came out the wrong size", or shares an STL, 3MF, OBJ or .blend file meant for a printer.
---

# Print-ready 3D models

A model that looks right on screen can still be unprintable. Check scale, mesh and geometry before the slicer, then confirm in the slicer before the printer.

## Steps
1. **Ask about the printer.** Technology (FDM filament or resin), nozzle size or layer height, build volume, material. Many limits below depend on these.
2. **Units and scale.**
   - Model in millimetres at real size. In Blender set the scene unit system and unit scale so 1 unit means 1 mm, or check the exporter's scale option.
   - Apply object scale and rotation before export (in Blender, Apply on the object's transforms). Unapplied scale is the most common "wrong size" cause.
   - Measure one known dimension after import into the slicer.
3. **Watertight mesh.**
   - Every edge must belong to exactly two faces: no holes, no loose vertices, no internal faces, no zero-thickness planes.
   - Merge duplicate vertices, fill holes, remove interior geometry; join overlapping parts with a boolean union or let the slicer merge them.
   - In Blender the bundled 3D Print Toolbox add-on can check for non-manifold edges, thin walls, overhangs and intersections. Menu locations and add-on availability change between versions, so tell the user to look it up in the current Blender manual rather than following a fixed path.
4. **Normals.** All faces must point outward. Recalculate outside normals and check with face orientation display.
5. **Wall thickness and details.**
   - FDM: walls at least about two nozzle widths (for a 0.4 mm nozzle, about 0.8 mm or more for parts that bear load).
   - Resin: thinner walls are possible, but hollow models need drain holes.
   - Details smaller than the nozzle or layer height will not print. Check the printer's and material's guidance.
6. **Overhangs and supports.** Faces leaning more than roughly 45 degrees from vertical usually need support on FDM. Reduce supports with chamfers instead of flat ceilings, splitting the model, or a better orientation.
7. **Tolerances for fitting parts.** Leave clearance between parts that slide or press together. Start with about 0.2 to 0.3 mm per side on FDM and print a small test piece first, since every printer differs. Holes often print slightly small.
8. **Orientation on the bed.** Largest flat face down for adhesion; layer lines along the direction of stress, not across it; visible faces away from supports.
9. **Export.** 3MF keeps units, colours and multiple parts and is preferred where supported; STL is universal but has no units, so confirm millimetres on import. Export only the selected object if the file holds helpers or cameras.
10. **Slicer check.** Look at the layer preview: first layer, gaps, floating islands, supports, estimated time and material. Fix the model rather than fighting the slicer.

## Pre-export checklist
- [ ] Real size in mm, scale and rotation applied
- [ ] No non-manifold edges, holes or internal faces
- [ ] Normals outward
- [ ] Walls and pins thicker than the printer's minimum
- [ ] Overhangs handled, clearance on fitting parts
- [ ] Flat base and chosen orientation
- [ ] Exported as 3MF or STL and re-measured in the slicer

## Example
A user's phone stand printed at 1/1000 of its size. Cause: the model was built in metres with scale not applied, and STL carries no units. Fix: set units to millimetres, apply scale, export to 3MF, re-measure the width in the slicer (it should match the design, for example 80 mm), then print.

## Pitfalls
- Text and logos embossed less than one or two layers high vanish.
- Booleans on messy meshes create new holes; check again after every boolean.
- Fitting parts modelled at exact size will not assemble.
- Very high mesh resolution makes huge files without better prints.

## Output
Give: printer assumptions, the problems found, fixes in order (scale, mesh, normals, thickness, supports, tolerances), recommended orientation, export format and settings, and what to verify in the slicer preview.
