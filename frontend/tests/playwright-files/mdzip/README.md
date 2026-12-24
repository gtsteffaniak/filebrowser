# MDZip preview fixtures

These small synthetic ZIP archives use MDZip spec 1.2.2. Both `project.mdz` and
`document.mdz` contain `manifest.json`, `index.md`, `guide/start.md` and an
embedded one-pixel PNG at `assets/pixel.png`. The manifest's `mode` is the only
difference. The entry point is `index.md`.

The overview links to the guide, a missing document and `https://example.com/`.
The guide links back using `../index.md#mdzip-preview-demo`. The overview also
contains a script and an image error handler that set `window.mdzipExecuted`,
so browser tests can check that document HTML is sanitized. They must never run.
`broken.mdz` is plain text, not ZIP data.

`corrupt-image.mdz` adds an undecodable `assets/corrupt.png` to the project
fixture to verify that an image error does not block the archive.
