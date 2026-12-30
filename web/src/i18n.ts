// A page reload switches module-level chart labels and the API locale together.
const requested = new URLSearchParams(window.location.search).get('lang')
export const language = requested === 'en' || requested === 'zh'
  ? requested
  : document.documentElement.lang === 'en' ? 'en' : 'zh'
export const t = (zh: string, en: string) => language === 'en' ? en : zh
export const demo = document.documentElement.dataset.demo === 'true'
export function switchLanguage() {
  const url = new URL(window.location.href)
  url.searchParams.set('lang', language === 'en' ? 'zh' : 'en')
  window.location.assign(url)
}
document.documentElement.lang = t('zh-CN', 'en')
document.title = 'cc-insights · ' + t('使用诊断', 'Agent diagnostics')
