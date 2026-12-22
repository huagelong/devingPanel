import {readFileSync, writeFileSync, mkdirSync} from 'node:fs';
import {resolve, dirname} from 'node:path';
import sidebars from './sidebars.js';

if (!process.argv[2]) throw Error('请指定 devingPanel 源码目录');
const source = resolve(process.argv[2], 'docs');
for (const {id} of sidebars.handbook.flatMap(section => section.items)) {
  if (id === 'intro') continue;
  let md = readFileSync(resolve(source, id + '.md'), 'utf8').replaceAll('\r\n','\n');
  if (id === 'components') md = md.split('\n## 验收用例')[0];
  md = md.replace('../../README.md#从源码启动桌面端','../intro.md#从源码启动桌面端');
  const target = resolve('docs', id + '.md');
  mkdirSync(dirname(target), {recursive: true});
  writeFileSync(target, md.trimEnd() + '\n');
}
