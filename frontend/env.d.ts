/// <reference types="vite/client" />
// 配置这个文件是 解决错误：找不到模块“@/views/login/index.vue”或其相应的类型声明。ts(2307)
// 这段代码告诉 TypeScript，所有以 .vue 结尾的文件都是 Vue 组件，可以通过 import 语句进行导入。这样做通常可以解决无法识别模块的问题。
declare module '*.vue' {
    import { Component } from 'vue'; const component: Component; export default component;
}

declare const __FRONTEND_VERSION__: string;
declare const __FRONTEND_COMMIT__: string;

// Vite 只给 BASE_URL / MODE / DEV / PROD 等内置键提供类型，自定义 VITE_* 需要显式声明。
interface ImportMetaEnv {
    /** '1' 时构建知识库专用版本（无聊天 / 沙盒 / 组织），见 vite.config.ts。 */
    readonly VITE_KB_ONLY?: string;
    /** 部署子路径前缀（如 /kb-proxy/），对应 vite 的 base。 */
    readonly VITE_BASE_PATH?: string;
}