const section = (label, entries) => ({
  type: 'category', label, collapsed: false,
  items: entries.map(([id, label]) => ({type: 'doc', id, label})),
});

module.exports = {handbook: [
  section('开始使用', [
    ['intro','下载安装'], ['guide/quick-start','第一次发布'], ['guide/concepts','基本概念'],
    ['guide/local-environment','本机环境'], ['guide/server-setup','服务器准备'],
  ]),
  section('配置项目', [
    ['guide/hosts','添加主机与查看日志'], ['guide/projects','新建或导入项目'],
    ['guide/environment','环境变量'], ['components','YAML 字段参考'],
  ]),
  section('构建与发布', [
    ['guide/java','Java JAR'], ['guide/golang','Go 程序'], ['guide/nodejs','Node.js 服务'],
    ['guide/static','静态网站'], ['guide/docker','Docker Compose'], ['guide/mixed','混合发布'],
    ['guide/release','预检与多主机发布'], ['guide/mcp','连接 Codex 和 Claude Code'],
  ]),
  section('部署案例', [
    ['examples/spring-boot','Spring Boot 与数据库'], ['examples/vue-java','Vue、Java 与 Nginx'],
    ['examples/multi-service','多服务部署到两台主机'],
  ]),
  section('维护与排错', [
    ['guide/rollback','恢复、回滚和清理'], ['guide/backup','备份、恢复与换电脑'],
    ['guide/troubleshooting','故障排查'],
  ]),
]};
