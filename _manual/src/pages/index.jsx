import React, {useState} from 'react';
import Link from '@docusaurus/Link';
import Layout from '@theme/Layout';
import Head from '@docusaurus/Head';
import styles from './home.module.css';

const repo = 'https://github.com/huagelong/devingPanel';
const guides = [
  ['java', 'Java', 'JAR'], ['golang', 'Go', '二进制'], ['nodejs','Node.js','服务'],
  ['static','静态网站','dist'], ['docker','Docker','Compose'], ['mixed','混合发布','多组件'],
];
const phases = [
  ['核对本机产物','先在自己的电脑上编译。检查构建命令和输出目录，发布前就能发现路径错误。','测试构建','本机','guide/projects'],
  ['选择目标主机','同一批组件可发往多台服务器。并行度设为 1 时，第一台检查通过后才会更新下一台。','发布预检','目标主机','guide/release'],
  ['检查与回滚','按主机查看各组件的状态。如果接口出现问题，可以只把接口切回保留的旧版本。','发布历史','已发布','guide/rollback'],
];
const rows = [
  [['api','mvn -B clean package','target/shop.jar'],['worker','go build -o dist/app .','dist/app'],['web','npm run build','dist/']],
  [['web-01','linux/amd64','预检通过'],['web-02','linux/amd64','预检通过']],
  [['api','shop-api.service','健康检查通过'],['worker','shop-worker.service','运行中'],['web','current/app','已切换']],
];

function Arrow({down=false}) {
  return <svg aria-hidden="true" width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d={down ? 'M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4' : 'M4 12h16m-7-7 7 7-7 7'}/>
  </svg>;
}

function Workflow() {
  const [step,select] = useState(0);
  const [, , title,sub,path] = phases[step];
  return <section className={styles.flow} aria-labelledby="demo">
    <div className={styles.wrap}>
      <h2 id="demo">从构建到回滚</h2>
      <div className={styles.interactive}>
        <div className={styles.choices}>{phases.map(([name,description],i) =>
          <button type="button" key={name} aria-label={name} aria-pressed={i===step} aria-controls="preview" onClick={()=>select(i)}>
            <span>0{i+1}</span><strong>{name}</strong>
            {i===step && <small>{description}</small>}
          </button>)}
        </div>
        <p className={styles.mobileSummary} aria-live="polite">{phases[step][1]}</p>
        <div className={styles.window} id="preview" aria-live="polite">
          <div className={styles.bar}><img src="/icon.png" alt="" width="21" height="21"/> devingPanel <span>流程示例</span></div>
          <div className={styles.preview}>
            <header>{title}<small>shop / {sub}</small></header>
            {rows[step].map(([name,detail,result])=><div className={styles.row} key={name}>
              <b>{name}</b><code>{detail}</code><span>✓ {result}</span>
            </div>)}
            <Link to={'/docs/'+path+'/'}>查看{['构建配置','发布步骤','回滚方法'][step]} <Arrow/></Link>
          </div>
        </div>
      </div>
      <div className={styles.tutorials}>
        <h2>按项目类型查看手册</h2>
        <div>{guides.map(([slug,name,label])=><Link key={slug} to={'/docs/guide/'+slug+'/'}>
          <b>{name}</b><small>{label}</small><Arrow/>
        </Link>)}</div>
      </div>
    </div>
  </section>;
}

export default function Home() {
  return <Layout title="本机构建，通过 SSH 发布到多台服务器" description="devingPanel 是开源桌面发布工具，支持 Java、Go、Node.js、静态网站与 Docker Compose 混合发布。下载客户端，查看配置示例和回滚指南。">
    <Head><meta name="page-type" content="software"/><meta name="site-kind" content="developer-tool"/></Head>
    <main>
      <section className={styles.hero}>
        <div className={styles.wrap}>
          <div className={styles.pitch} data-enter="">
            <div className={styles.kicker}><i aria-hidden="true">&gt;_</i> 开源桌面发布工具</div>
            <h1>本机构建，<br/>一键发布到<em>多台主机</em></h1>
            <p>通过 SSH 将应用、网站和容器部署到 Linux 服务器。<br className={styles.wide}/>支持混合发布、健康检查和版本回滚，无需安装代理。</p>
            <div className={styles.actions}>
              <a className={styles.download} href={repo+'/releases/latest'}><Arrow down/>下载客户端</a>
              <Link to="/docs/guide/quick-start/">快速入门 <Arrow/></Link>
            </div>
            <Link className={styles.platforms} to="/docs/intro/" aria-label="Windows、macOS 和 Linux 安装说明">
              <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M1 3 9 2v7H1zm9-1.2 9-1.3V9h-9zM1 10h8v7l-8-1zm9 0h9v9l-9-1.6z"/></svg>Windows
              <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M17.1 1.2C17 3.6 15.2 6 12.5 6c-.2-2.1 2-4.7 4.6-4.8Zm4.4 15.7c-.8 2.4-2.8 6-5 6-1.3 0-2.3-1-4.1-1s-2.7 1-4 1c-2.5 0-6.1-5.5-6.1-10.4 0-3.7 2.4-6.4 5.8-6.4 1.5 0 3.2 1.1 4.1 1.1s2.8-1.2 4.7-1.2c1.2 0 3.2.5 4.4 2.3-4 2.4-3.6 7 .2 8.6Z"/></svg>macOS
              <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 1c-3.2 0-4.8 2.3-4.8 6.1 0 4.2-5.4 7.4-3.6 11L2 21l6 .9 1-1a14 14 0 0 0 6 0l1 1 6-.9-1.6-3c1.9-4-3.6-6.9-3.6-11C16.8 3.4 15 1 12 1Zm0 7.2L15 10l-3 1.8L9 10l3-1.8Zm-2.5 3.3L12 13l2.5-1.5c3 3.8 3 8.2-2.5 8.2s-5.5-4.4-2.5-8.2Z"/></svg>Linux
            </Link>
          </div>
          <img className={styles.diagram} src="/network.svg" alt="一台开发电脑通过 SSH 将构建产物传到两台服务器" width="690" height="520" fetchPriority="high"/>
        </div>
      </section>
      <Workflow/>
    </main>
  </Layout>;
}
