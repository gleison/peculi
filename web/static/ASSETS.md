# Local assets

Runtime uses only embedded same-origin resources, with no CDN or build step.
The palette follows the identity reference below; the Peculi geometric mark is original,
not the “Por Curiosidade” wordmark. Nunito Latin regular (400) is unchanged;
browsers synthesize bold. No font subset generation is needed.

## Immutable upstream artifacts

### HTMX 2.0.11 (0BSD)

- Package: https://registry.npmjs.org/htmx.org/-/htmx.org-2.0.11.tgz
- Registry metadata: https://registry.npmjs.org/htmx.org/2.0.11
- Registry integrity (verified against downloaded archive): `sha512-Thx/WtpeOQqSrqBCw/A1cwGJGg4UrVa3+sW0GmrM3p4gJgO89ecH4qtbnyzDDWFvBTqjnIMCgELTNt636dtamA==`
- Archive SHA-256: `165a2655073e9e6e55e307a7c74e8ebcdb76afb7701f9c16cfd106a13add408e`
- Extracted unchanged: `package/dist/htmx.min.js`, `package/LICENSE`.

### @fontsource/nunito 5.2.7 (OFL-1.1)

- Package: https://registry.npmjs.org/@fontsource/nunito/-/nunito-5.2.7.tgz
- Registry metadata: https://registry.npmjs.org/@fontsource/nunito/5.2.7
- Registry integrity (verified against downloaded archive): `sha512-pmtBq0H9ex9nk+RtJYEJOD9pag393iHETnl/PVKleF4i06cd0ttngK5ZCTgYb5eOqR3Xdlrjtev8m7bmgYprew==`
- Archive SHA-256: `a8a74f2a18579db91fad49bcd314dc62545feadf56a060a9fc1ed3eb4f03a4bb`
- Extracted unchanged: `package/files/nunito-latin-400-normal.woff2`, `package/LICENSE`.

### Visual identity (MIT)

Reference commit: `1efee0d8a1e50aa3da8b1124efa756915d33f395`.
Base URL: https://raw.githubusercontent.com/gleison/identidade-visual/1efee0d8a1e50aa3da8b1124efa756915d33f395/

- `README.md` SHA-256: `734dcbc4a2e925ef6dc6204e695315524606b8597430fcc92db2ce7ae0179428`
- `assets/visual.svg` SHA-256: `5459105efab1c6d361fd1585d2c42964e5ea29e4424807219c0ae6d28663b30f`
- `LICENSE` SHA-256: `e4951d820829163ec44f73ff0621757dcee89a91e3953668ef3803612f941b2c`

## Distributed vendor files (SHA-256)

- `htmx-2.0.11.min.js`: `d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717`
- `nunito-latin.woff2`: `a5906e15ceb68f73d3b2c2076b4057c3f6ed401186d56283b45ce12944ca0735`
- `licenses/Nunito-OFL.txt`: `40991bfa02ac620aae16dc527f3c47765a25e43f270d4c301ee6ab663a8d9015`
- `licenses/htmx-LICENSE.txt`: `d3d2456f76414f2456104660ebd65aff1c04cd7966b942bdabd63f3cdb316a38`
- `licenses/identidade-visual-LICENSE.txt`: `e4951d820829163ec44f73ff0621757dcee89a91e3953668ef3803612f941b2c`

To reproduce: fetch the versioned registry metadata and archive, compare the
base64 SHA-512 archive digest with `dist.integrity` **before** extracting these
specific members, then compare SHA-256 above. All license notices are served
under `/assets/licenses/`; this manifest is `/assets/ASSETS.md`.
Network is needed only to obtain/verify source artifacts, never at runtime.
