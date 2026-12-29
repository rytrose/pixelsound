# pixelsound

Sonifies images: each pixel's color is turned into sound, either by scrubbing
through an audio file or by driving a sine wave. pixelsound is written in Go
and compiled to WebAssembly for the browser.

## Layout

| Path | Contents |
|---|---|
| `api/` | The `PixelSound` interface: how an image is traversed and sonified |
| `traversal/` | Ways to walk an image (`Random`, `TtoBLtoR`) |
| `sonification/` | Ways to turn a color into sound (`AudioScrubber`, `SineColor`) |
| `player/` | Plays a `PixelSound` through the speaker ([beep](https://github.com/gopxl/beep)) |
| `wasm/` | The browser build: exposes the JavaScript API below |
| `example/` | A minimal page for trying the build by hand |

## Building

Requires Go (the toolchain version is pinned in `go.mod`; Go downloads it if needed).

```bash
scripts/build.sh [output-dir]   # default: dist/
```

This writes three files:

- `pixelsound.wasm`: the program.
- `wasm_exec.js`: Go's JavaScript glue. It is copied from the toolchain that
  built the binary, and must always be served together with that binary.
- `VERSION`: the `git describe` of the build, also exposed as `pixelsound.version`.

To try it:

```bash
scripts/build.sh example && python3 -m http.server -d example
```

then open <http://localhost:8000>.

Serve `pixelsound.wasm` as `application/wasm` so `WebAssembly.instantiateStreaming`
works. Browsers only allow audio output in a secure context (HTTPS or localhost).

## JavaScript API

Load and start the program once per page:

```js
// <script src="wasm_exec.js"></script> first
const go = new Go();
const { instance } = await WebAssembly.instantiateStreaming(
  fetch("pixelsound.wasm"), go.importObject);
go.run(instance); // don't await: it settles only if the Go program exits
const ps = globalThis.pixelsound; // set synchronously by go.run
```

`globalThis.pixelsound` is set before `go.run()` returns, and a
`pixelsoundready` event is dispatched on `globalThis`. The Go runtime can't be
restarted, so load it at most once per page and reuse it.

| Function | Description |
|---|---|
| `version` | Build version string. |
| `init(): Promise<void>` | Starts audio output. Call it from a user gesture such as a click. Without one, it resolves on the user's next click, key press or touch. Safe to call again. Everything else below needs it. |
| `setImage(bytes: Uint8Array): Promise<{width, height}>` | Decodes a PNG, JPEG, GIF or WebP image to play. |
| `setAudio(bytes: Uint8Array): Promise<{samples, sampleRate, duration}>` | Decodes an MP3, WAV, Ogg Vorbis or FLAC file and switches to audio scrubbing: red picks the position in the file, green the length of the slice, blue the playback speed. |
| `useSineColor()` | Switches to a sine wave: red picks the pitch, green the duration. Needs no audio file. |
| `playAt(x, y, retrigger = false): boolean` | Plays the pixel at fractional coordinates (0–1) of the image, stopping anything playing. For pointer movement: moving within the pixel already playing doesn't restart it, unless `retrigger` is true (e.g. for a click). Anything else that changes playback (`stop()`, `traverseFrom()`, a new image or sound) resets that. Returns whether a pixel was played, so `false` also when there's no image or sound set yet. |
| `traverseFrom(x, y, traversal = "random"): boolean` | Plays continuously from fractional coordinates, following `"random"` or `"scan"` (left to right, top to bottom). |
| `stop()` | Stops playback. |
| `setPaused(paused: boolean)`, `setMuted(muted: boolean)` | Pause or mute output. |
| `setVolume(v: number)` | Volume as a power of 2: `0` is unchanged, `-1` is half, `1` is double. |
| `getState(): {point, scrub}` | What is playing, for drawing each animation frame. `point` is `{x, y, fx, fy, color: [r, g, b]}` or `null`; `x`/`y` are image pixels and `fx`/`fy` fractions of the image size. `scrub` is the position last played in the audio file as a fraction (0–1), or `null`. |

Pass file contents as `new Uint8Array(await file.arrayBuffer())`. Synchronous
functions throw an `Error` for bad arguments or before `init()`; asynchronous
ones reject. The page owns the canvas, input and drawing: pixelsound does
not touch the DOM.

## History

pixelsound used to be compiled to JavaScript with GopherJS, and also had a
desktop app built with [pixel](https://github.com/faiface/pixel) plus a
standalone Next.js site. Those were removed in the move to WebAssembly. For a
reference implementation of the desktop app (`ui/thick/`) or the old browser
UI and site (`ui/browser/`, `site/`), look in the git history: commit
`9e704fa` is the last one with them.
