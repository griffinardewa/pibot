import { cp, mkdir, readFile, readdir, rm, writeFile } from "node:fs/promises";
import { basename, extname, resolve } from "node:path";
import { brotliCompressSync, constants, gzipSync } from "node:zlib";
import Eleventy from "@11ty/eleventy";
import { build, transform } from "esbuild";
import postcss from "postcss";

const read = path => readFile(path, "utf8");
const out = "dist";
await rm(out, { recursive: true, force: true });
await mkdir(out);
await cp("public", out, { recursive: true });
for (const file of await readdir("src/fonts")) {
  if (file.endsWith(".txt")) await cp("src/fonts/" + file, out + "/licenses/" + file);
}

const pages = {
  landing: "index",
  auth: "auth",
  legal: "shared/no-zoom",
  dashboard: "dashboard/controller",
};

// Preserve the cascade, media queries and shared rules. Omit unrelated landing
// components from the smaller auth and legal pages, including their animations.
async function scopedStyles(bundle) {
  const site = postcss.parse(await read("src/styles/site.css"));
  const names = bundle === "auth" ? ["login", "daftar"] : bundle === "landing" ? ["index"] : ["kebijakan-privasi", "syarat-ketentuan"];
  const html = (await Promise.all(names.map(page => read("src/pages/" + page + ".njk")))).join(" ");
  const dynamic = bundle === "landing" ? [
    await read("src/js/landing.js"),
    ...await Promise.all((await readdir("src/js/landing")).map(f => read("src/js/landing/" + f))),
  ].join(" ") : "";
  const classes = new Set((html + " " + dynamic).match(/[\w-]+/g));
  site.walkRules(rule => {
    const keep = rule.selectors.some(selector => {
      const first = selector.match(/\.([a-zA-Z][\w-]*)/);
      return !first || classes.has(first[1]) || first[1].startsWith("is-");
    });
    if (!keep) rule.remove();
  });
  site.walkAtRules(at => {
    if (at.nodes && !at.nodes.some(node => node.type !== "comment")) at.remove();
  });
  const extra = bundle === "auth" ? "auth" : bundle === "landing" ? "pivko-select" : "";
  return '@import "../fonts/public.css";\n' + site + (extra ? await read("src/styles/" + extra + ".css") : "");
}

const settings = {
  publicPath: "/assets", bundle: true, target: "es2022", legalComments: "none", metafile: true,
  entryNames: "[name]-[hash]", chunkNames: "panel-[name]-[hash]", assetNames: "[name]-[hash]",
  outdir: "dist/assets", loader: { ".woff2": "file", ".html": "text" },
};
// Cover common UI text without a second network round trip. The full original
// font faces remain available for names and messages using other characters.
const coreRange = "U+0020-007E,U+00A0,U+00A9,U+00B7,U+00D7,U+2013-2014,U+2018-201D,U+2022,U+2026,U+2191,U+2193,U+2212";
let primaryFaces = "";
for (const [family, file, weights] of [
  ["Instrument Sans", "instrumentsans-1-core", [400,500,600,700]],
  ["Red Hat Text", "redhattext-3-core", [500,600,700]],
]) {
  const font = await readFile("src/fonts/" + file + ".woff2", "base64");
  for (const weight of weights) {
    primaryFaces += '@font-face{font-family:"' + family + '";font-weight:' + weight +
      ';font-display:swap;unicode-range:' + coreRange + ';src:url(data:font/woff2;base64,' + font + ') format("woff2")}';
  }
}
const logo = "data:image/svg+xml;base64," + await readFile("public/logos/logo.svg", "base64");
const assets = {};
for (const [bundle, page] of Object.entries(pages)) {
  const dashboard = bundle === "dashboard";
  const js = await build({
    ...settings, format: "esm", splitting: dashboard, minify: true,
    entryPoints: { [bundle]: "src/js/" + page + ".js" },
  });
  const css = await build({
    ...settings, minifyWhitespace: true, minifySyntax: false, publicPath: "/assets",
    ...(dashboard ? { entryPoints: { dashboard: "src/styles/workspace.css" } } : {
      stdin: { contents: await scopedStyles(bundle), loader: "css", resolveDir: resolve("src/styles") },
      entryNames: bundle + "-[hash]",
    }),
  });
  const main = Object.keys(js.metafile.outputs).find(f => basename(f).startsWith(bundle + "-"));
  const sheet = Object.keys(css.metafile.outputs).find(f => f.endsWith(".css"));
  const script = await read(main);
  const styles = await read(sheet);
  assets[bundle] = { script, styles: styles + primaryFaces };
  await Promise.all([rm(main), rm(sheet)]);
}

const entry = await transform(await read("src/js/dashboard/entry.js"), {
  format: "iife", target: "es2022", minify: true,
});
const site = new Eleventy("src/pages", out, {
  configPath: false,
  config(config) {
    config.addTransform("local-logo", html => html.replaceAll('src="logos/logo.svg"', 'src="' + logo + '"'));
    config.addGlobalData("assets", assets);
    config.addGlobalData("bootstrap", entry.code);
  },
});
await site.write();

for (const file of await readdir(out, { recursive: true })) {
  if (![".js", ".css", ".html", ".svg"].includes(extname(file))) continue;
  const path = out + "/" + file;
  const data = await readFile(path);
  await Promise.all([
    writeFile(path + ".br", brotliCompressSync(data, { params: { [constants.BROTLI_PARAM_QUALITY]: 9 } })),
    writeFile(path + ".gz", gzipSync(data, { level: 9 })),
  ]);
}
