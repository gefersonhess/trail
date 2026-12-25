# Embedded files

These are copies of released files, unchanged. To update one, replace it and
its line here, then run the package's tests.

| File | From | Licence |
| --- | --- | --- |
| `pele.js` | npm `pele` 1.13.0, `dist/pele.global.js` | MIT, `pele.LICENSE` |
| `resvg.wasm` | npm `@resvg/resvg-wasm` 2.6.2, `index_bg.wasm`; source at <https://github.com/thx/resvg-js> | MPL-2.0, `resvg.LICENSE` |
| `LiberationSans-*.ttf` | Debian `fonts-liberation` 1:2.1.5-3; source at <https://github.com/liberationfonts> | OFL-1.1, `LiberationSans.LICENSE` |

A new `resvg.wasm` imports functions under new names: `glue.go` lists the ones
this build asks for.
