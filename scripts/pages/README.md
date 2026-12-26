# Kiln Docs on GitHub Pages

The site at [tyharg.com/kiln](https://tyharg.com/kiln/) uses the same chapter data, styles and jug as the built-in guide. Edit the guide in `cmd/kiln/base/web/app/docs` and the reference articles in `docs`. The quickstart is the landing page. The static search index is built from those sources.

From the repository root, use Node 24 and npm.

```sh
npm --prefix scripts/pages ci --ignore-scripts
npm --prefix scripts/pages run build
python3 -m http.server 4000 --bind 127.0.0.1 --directory .kiln/pages
```

Open http://127.0.0.1:4000/. The Kiln Docs workflow deploys only the generated site when the relevant files change on main. To republish manually, run the workflow in GitHub Actions.
