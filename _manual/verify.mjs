import {readFileSync, existsSync} from 'node:fs';
import {strict as assert} from 'node:assert';
import sidebars from './sidebars.js';
import config from './docusaurus.config.js';

const directory = new URL('../docs/', import.meta.url);
const load = name => readFileSync(new URL(name, directory), 'utf8');
const host = new URL(config.url).host;
assert.equal(load('CNAME').trim(), host);
assert.ok(existsSync(new URL('.nojekyll', directory)));
const search = load('search-index.json');
assert.ok(search.includes('回滚'));
const routes = ['/', ...sidebars.handbook.flatMap(group => group.items.map(doc => '/docs/' + doc.id + '/'))];
const files = new Map(routes.map(path => [path, load(path.slice(1) + 'index.html')]));
const sitemap = load('sitemap.xml');
for (const [path, html] of files) {
  assert.ok(!html.includes('\0'), '页面有空字符 ' + path);
  const base = config.url + path;
  assert.ok(html.includes('rel="canonical" href="' + base + '"'), path);
  assert.ok(sitemap.includes('<loc>' + base + '</loc>'), path);
  for (const [, value] of html.matchAll(/<(?:a|img|link|script)\b[^>]*?\s(?:href|src)="([^"]+)"/g)) {
    const url = new URL(value, base);
    if (url.host !== host || url.hash.startsWith('#__docusaurus')) continue;
    const target = files.get(url.pathname);
    if (target && url.hash) {
      const fragment = decodeURIComponent(url.hash.slice(1));
      assert.ok(target.includes('id="' + fragment + '"'), path + ' -> ' + value);
    } else {
      assert.ok(target || existsSync(new URL(url.pathname.slice(1), directory)), path + ' -> ' + value);
    }
  }
}
console.log('已检查 ' + routes.length + ' 个页面的地址、链接、锚点和资源，以及域名、站点地图和中文搜索。');
