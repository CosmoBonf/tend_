import { defineConfig } from 'vite'

// The page is served by the window from files embedded in it, so every path
// is relative and nothing is fetched from a network.
// hunspell-asm calls modules it imported whole — nanoid, unixify and its
// own emscripten runtime — as functions, which only CommonJS allowed: the
// module was the function. Bundled as ES modules, the spelling checker threw
// as it started ("t is not a function"); each is imported as the function.
const nanoidNamed = {
  name: 'nanoid-named',
  transform(code, id) {
    if (!/hunspell-asm|emscripten-wasm-loader/.test(id)) return null
    return code
      .replace("import * as nanoid from 'nanoid';", "import nanoid from 'nanoid';")
      .replace("import * as unixify from 'unixify';", "import unixify from 'unixify';")
      .replace("import * as runtime from './lib/node/hunspell';", "import runtime from './lib/node/hunspell';")
  },
}

export default defineConfig({
  plugins: [nanoidNamed],
  base: './',
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    target: 'es2022',
    chunkSizeWarningLimit: 8000,
    assetsInlineLimit: 0,
  },
  worker: { format: 'es', plugins: () => [nanoidNamed] },
  assetsInclude: ['**/*.aff', '**/*.dic', '**/*.wasm'],
})
