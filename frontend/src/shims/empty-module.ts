/**
 * KB_ONLY 构建用的空模块占位。
 *
 * 知识库专用构建（VITE_KB_ONLY=1）不提供聊天与沙盒页面，但依赖图里仍可能
 * 残留 `@novnc/novnc` / `@xterm/*` 的引用（终端、远程桌面只在沙盒里出现）。
 * vite.config.ts 在 KB_ONLY 时把这三个包别名到这里：打包结果不会包含这些
 * 浏览器端重量级依赖，也不会因为可选依赖缺失而构建失败。
 *
 * 只在 KB_ONLY 构建里生效；正常构建仍解析真实包。
 */
const EmptyStub = class EmptyStub {}

export const Terminal = EmptyStub
export const FitAddon = EmptyStub

const emptyModule = Object.freeze({})
export default emptyModule
