# Docs site

The [docs.portlyn.dev](https://docs.portlyn.dev) site. Astro + Starlight.

```bash
npm install
npm run dev      # local preview on http://localhost:4321
npm run build    # static output in dist/
```

Pages are Markdown/MDX under `src/content/docs`. A new page also needs its place in the sidebar in `astro.config.mjs`.

## Deploy

Cloudflare Pages, pointed at this repo:

- Root directory: `website`
- Build command: `npm run build`
- Output directory: `dist`

Add `docs.portlyn.dev` as a custom domain in the Pages project. No API tokens or secrets needed.
