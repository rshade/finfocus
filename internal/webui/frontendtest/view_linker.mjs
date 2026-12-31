import { readFile } from 'node:fs/promises';
import vm from 'node:vm';

const spotUrl = new URL('../static/spot.js', import.meta.url).href;
const appUrl = new URL('../static/app.js', import.meta.url).href;
const chartUrl = new URL('../static/history-chart.js', import.meta.url).href;
const historyUrl = new URL('../static/history.js', import.meta.url).href;
const headerNavUrl = new URL('../static/header-nav.js', import.meta.url).href;
const declaredAtUrl = new URL('../static/declared-at.js', import.meta.url).href;
const assetExportUrl = new URL('../static/asset-export.js', import.meta.url).href;
const licensesUrl = new URL('../static/licenses.js', import.meta.url).href;
const textBreaksUrl = new URL('../static/text-breaks.js', import.meta.url).href;

// Link app.js against its one static import, header-nav.js, which imports
// nothing. Every harness that evaluates the real app.js links it here.
export async function linkApp(app, context) {
  const headerNav = new vm.SourceTextModule(await readFile(new URL(headerNavUrl), 'utf8'), { context });
  await headerNav.link((specifier) => {
    throw new Error(`header-nav.js imports unexpected module ${specifier}`);
  });
  await app.link((specifier) => {
    if (new URL(specifier, appUrl).href !== headerNavUrl) throw new Error(`app.js imports unexpected module ${specifier}`);
    return headerNav;
  });
}

// Link a view against its production helpers and the test's app stub.
// Require exact relative import targets, as the browser does.
export async function linkView(mod, app, context, view) {
  const viewUrl = new URL(`../static/views/${view}.js`, import.meta.url);
  const spot = new vm.SourceTextModule(await readFile(new URL(spotUrl), 'utf8'), { context });
  await spot.link((specifier) => {
    const target = new URL(specifier, spotUrl).href;
    if (target !== appUrl) throw new Error(`spot.js imports unexpected module ${specifier}`);
    return app;
  });
  const chart = new vm.SourceTextModule(await readFile(new URL(chartUrl), 'utf8'), { context });
  await chart.link((specifier) => {
    if (new URL(specifier, chartUrl).href !== appUrl) throw new Error(`history-chart.js imports unexpected module ${specifier}`);
    return app;
  });
  const history = new vm.SourceTextModule(await readFile(new URL(historyUrl), 'utf8'), { context });
  await history.link((specifier) => {
    const target = new URL(specifier, historyUrl).href;
    if (target === appUrl) return app;
    if (target === chartUrl) return chart;
    throw new Error(`history.js imports unexpected module ${specifier}`);
  });
  const declaredAt = new vm.SourceTextModule(await readFile(new URL(declaredAtUrl), 'utf8'), { context });
  await declaredAt.link((specifier) => {
    if (new URL(specifier, declaredAtUrl).href !== appUrl) throw new Error(`declared-at.js imports unexpected module ${specifier}`);
    return app;
  });
  const textBreaks = new vm.SourceTextModule(await readFile(new URL(textBreaksUrl), 'utf8'), { context });
  await textBreaks.link((specifier) => {
    if (new URL(specifier, textBreaksUrl).href !== appUrl) throw new Error(`text-breaks.js imports unexpected module ${specifier}`);
    return app;
  });
  const licenses = new vm.SourceTextModule(await readFile(new URL(licensesUrl), 'utf8'), { context });
  await licenses.link((specifier) => {
    const target = new URL(specifier, licensesUrl).href;
    if (target === appUrl) return app;
    if (target === textBreaksUrl) return textBreaks;
    throw new Error(`licenses.js imports unexpected module ${specifier}`);
  });
  const assetExport = new vm.SourceTextModule(await readFile(new URL(assetExportUrl), 'utf8'), { context });
  await assetExport.link((specifier) => {
    if (new URL(specifier, assetExportUrl).href !== appUrl) throw new Error(`asset-export.js imports unexpected module ${specifier}`);
    return app;
  });
  await mod.link((specifier) => {
    const target = new URL(specifier, viewUrl).href;
    if (target === textBreaksUrl) return textBreaks;
    if (target === spotUrl) return spot;
    if (target === licensesUrl) return licenses;
    if (target === assetExportUrl) return assetExport;
    if (target === declaredAtUrl) return declaredAt;
    if (target === appUrl) return app;
    if (target === historyUrl) return history;
    throw new Error(`${view}.js imports unresolvable module ${specifier}`);
  });
}
