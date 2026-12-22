const repo = 'https://github.com/huagelong/devingPanel';
module.exports = {
  title: 'devingPanel', tagline: '本机构建，通过 SSH 发布到多台服务器',
  url: 'https://devingpanel.devinghub.com', baseUrl: '/', trailingSlash: true,
  favicon: 'icon.png', onBrokenLinks: 'throw', markdown: {format:'md', hooks:{onBrokenMarkdownLinks:'throw'}},
  i18n: {defaultLocale:'zh-Hans', locales:['zh-Hans']},
  presets: [['classic', {
    docs: {sidebarPath: require.resolve('./sidebars.js'), showLastUpdateTime:false},
    blog: false, theme: {customCss: require.resolve('./src/css/custom.css')},
    sitemap: {ignorePatterns:['/search/**']},
  }]],
  themes: [['@easyops-cn/docusaurus-search-local', {
    hashed:true, language:['zh','en'], indexBlog:false, highlightSearchTermsOnTargetPage:true,
  }]],
  themeConfig: {
    colorMode:{defaultMode:'light', respectPrefersColorScheme:false},
    navbar:{title:'devingPanel',logo:{alt:'',src:'icon.png'}, items:[
      {to:'/docs/intro/',label:'使用手册',activeBaseRegex:'^/docs/(?!examples/|guide/troubleshooting/)',position:'left'},
      {to:'/docs/examples/spring-boot/',label:'部署案例',activeBaseRegex:'^/docs/examples/',position:'left'},
      {to:'/docs/guide/troubleshooting/',label:'故障排查',position:'left'},
      {type:'search',position:'right'},
      {href:repo,label:'GitHub',position:'right',className:'source-link'},
    ]},
    footer:{copyright:'© devingPanel · <a href="'+repo+'">项目源码</a> · <a href="'+repo+'/issues">反馈问题</a>'},
    prism:{additionalLanguages:['powershell','bash','go','nginx','docker','batch']},
  },
};
