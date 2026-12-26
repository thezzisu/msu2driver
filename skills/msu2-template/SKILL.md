---
name: msu2-template
description: Create, validate, export, and preview declarative YAML layout templates for msu2driver (160x80 landscape and 80x160 portrait).
---

# msu2driver Template Authoring

Templates use declarative YAML with Ink-inspired flex primitives (`column`, `row`, `stack`) and pixel-crisp 10px CJK/Japanese/English/symbol rendering.

## Workflow

```bash
msu2driver templates list
msu2driver templates export sys-bars        # copies into user config dir
msu2driver templates validate my.yaml
msu2driver render -t my.yaml -o preview.png --data '{"Title":"test","Progress":65}'
msu2driver render -t sys-portrait -o portrait_phys.png --apply-rotate
```

## Node Types

- Containers: `column`, `row`, `stack`, `rect`, `spacer`
- Widgets: `text`, `bar`, `sparkline`, `bitmap` (inline pixel art using `#`/`1`/`X`), `image`

## Available Host Metrics

`Host`, `Time`, `TimeHM`, `Date`, `CPU`, `RAM`, `RAMUsedGB`, `RAMTotalGB`, `Disk`, `Load1`, `Load5`, `NetUp`, `NetDown`, `NetUpKB`, `NetDownKB`, `CPUHistory`, `RAMHistory`.

## Common Properties

- Layout: `width`, `height`, `flex`, `padding` (`[all]`, `[v,h]`, `[t,r,b,l]`), `gap`, `align` (`start|center|end`), `justify` (`start|center|end|between`)
- Chrome: `background`, `border` (hex `#RGB`/`#RRGGBB`/`#RRGGBBAA`)
- Content: `text` (Go `text/template`), `value` (numeric template expr for `bar`/threshold `rules`), `series` (`CPUHistory`/`RAMHistory`), `color`, `track_color`, `scale` (integer text/bitmap scale), `rules` (`gte`/`lte`/`color`), `rows` (bitmap pixel rows), `src` (image path)
- Rotation: set `rotate: 0|90|180|270` in the template header; portrait `80x160` templates default to `90` when rendered to the physical `160x80` panel.
