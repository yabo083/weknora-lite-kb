#!/usr/bin/env bash
# 构建 WeKnora Lite（KB-only）发行包：前端 + anydoc 静态库 + 后端 + tar.gz。
#
# 在仓库任意目录执行均可，脚本自行定位仓库根。
#
# 用法:
#   scripts/build-weknora-lite-kb.sh
#   SKIP_FRONTEND=1 scripts/build-weknora-lite-kb.sh      # 复用已有根 web/
#   SKIP_ANYDOC=1 scripts/build-weknora-lite-kb.sh        # 要求 anydoc 静态库已存在
#   VERSION=0.9.1-kb1 scripts/build-weknora-lite-kb.sh    # 覆盖写入二进制的版本号
#
# 平台：在原生机器上构建。Linux 产出 weknora-lite，Windows（Git Bash / MSYS2，
# OS=Windows_NT 或 uname 报 MINGW*/MSYS*/CYGWIN*）产出 weknora-lite.exe 与
# win32-amd64 清单键。Windows 构建需要 MinGW GCC（见 scripts/build-anydoc-lib.sh）。
#
# 环境变量:
#   TESSDATA_SOURCE_DIR  tessdata_best 语言包目录，默认
#                        /root/chatluna/data/chatluna-kb/tessdata
#   MIN_PLUGIN_VERSION   安装器要求的最低插件版本，默认 0.1.0
#   RELEASE_BASE_URL     清单中产物的下载前缀，默认本仓库 GitHub Release 地址
#
# 产物（<platform> = linux-amd64 | linux-arm64 | win32-amd64）:
#   dist/weknora-lite[.exe]
#   dist/weknora-lite-kb-<platform>.tar.gz
#   dist/weknora-lite-kb-<platform>.tar.gz.sha256
#   dist/release-<platform>.json
#   dist/release.json
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${ROOT_DIR}"

requested_version="${VERSION:-}"
pkg_name="weknora-lite-kb"
out_dir="${ROOT_DIR}/dist"
stage_dir="${out_dir}/${pkg_name}"
web_dir="${ROOT_DIR}/web"
frontend_dir="${ROOT_DIR}/frontend"
version_file="${ROOT_DIR}/VERSION"

log() { printf '>> %s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

# ── 平台 ─────────────────────────────────────────────────────────────────
# 每个平台都在自己的原生 runner 上构建，脚本不交叉编译。Windows 由 Git Bash /
# MSYS2 的 uname（MINGW*/MSYS*/CYGWIN*）识别，只有未提供 uname 时才看 OS 变量。
# 系统族 + 架构决定二进制名、anydoc 静态库路径与清单键。
host_system="$(uname -s 2>/dev/null || printf '%s' "${OS:-unknown}")"
case "${host_system}" in
    Linux) os_family=linux ;;
    MINGW*|MSYS*|CYGWIN*|Windows_NT) os_family=windows ;;
    *) die "不支持的构建平台: ${host_system}（只支持 Linux 与 Windows/Git Bash）" ;;
esac

host_machine="$(uname -m 2>/dev/null || printf '%s' "${PROCESSOR_ARCHITECTURE:-unknown}")"
case "${os_family}:${host_machine}" in
    linux:x86_64|linux:amd64) arch=amd64 ;;
    linux:aarch64|linux:arm64) arch=arm64 ;;
    windows:x86_64|windows:amd64|windows:AMD64) arch=amd64 ;;
    *) die "不支持的架构: ${os_family}/${host_machine}（只支持 linux-amd64、linux-arm64、win32-amd64）" ;;
esac

case "${os_family}" in
    linux)
        platform="linux-${arch}"
        anydoc_lib="${ROOT_DIR}/third_party/anydoc-go/lib/linux_${arch}_gnu/libanydoc_go.a"
        anydoc_target=""
        exe_suffix=""
        ;;
    windows)
        # anydoc 目前只有 windows_amd64 归档；没有 arm64 静态库就不假装支持。
        [ "${arch}" = "amd64" ] || die "Windows 发行包目前只支持 win32-amd64（当前 ${host_machine}）"
        platform="win32-amd64"
        anydoc_lib="${ROOT_DIR}/third_party/anydoc-go/lib/windows_amd64/libanydoc_go.a"
        # 必须走 GNU 目标：cgo 用 MinGW GCC 链接；msvc 归档要 MSVC 的 link.exe。
        anydoc_target="x86_64-pc-windows-gnu"
        exe_suffix=".exe"
        ;;
esac

bin_name="weknora-lite${exe_suffix}"
binary="${out_dir}/${bin_name}"
tarball="${out_dir}/${pkg_name}-${platform}.tar.gz"

tessdata_source="${TESSDATA_SOURCE_DIR:-/root/chatluna/data/chatluna-kb/tessdata}"
min_plugin_version="${MIN_PLUGIN_VERSION:-0.1.0}"

# install(1) 在 MSYS2 里存在，但精简的 Git Bash 不一定带；cp + chmod 等价。
install_exec() {
    if command -v install >/dev/null 2>&1; then
        install -m 0755 "$1" "$2"
    else
        cp "$1" "$2" && chmod 0755 "$2"
    fi
}

install_data() {
    if command -v install >/dev/null 2>&1; then
        install -m 0644 "$1" "$2"
    else
        cp "$1" "$2" && chmod 0644 "$2"
    fi
}

file_sha256() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    else
        shasum -a 256 "$1" | awk '{print $1}'
    fi
}

# tessdata_best 语言包必须逐字节匹配：上游静默换包会改变 OCR 识别结果。
# 失败时明确报出缺失文件或实际/期望 sha256，绝不退化成静默使用旧包。
install_tessdata_pack() {
    local name="$1" expected="$2"
    local source="${tessdata_source}/${name}.traineddata"
    [ -f "${source}" ] || die "缺少 tessdata_best 语言包: ${source}（设置 TESSDATA_SOURCE_DIR 指向含 chi_sim/eng 的目录）"
    local actual
    actual="$(file_sha256 "${source}")" || die "无法计算 sha256: ${source}"
    [ -n "${actual}" ] || die "无法计算 sha256: ${source}"
    [ "${actual}" = "${expected}" ] || die "tessdata_best 校验失败: ${source} sha256=${actual}，期望 ${expected}"
    install_data "${source}" "${stage_dir}/tessdata/${name}.traineddata"
}

# 发行版本串：缺失时补一个默认值（不覆盖已有文件），保证包内 VERSION 与
# release.json 始终有值。get_version.sh 也读这个文件。
if [ ! -f "${version_file}" ]; then
    printf '0.9.1-kb+1\n' > "${version_file}"
    log "创建根 VERSION（0.9.1-kb+1）"
fi

# ── 前置检查 ──────────────────────────────────────────────────────────────
command -v go >/dev/null 2>&1 || die "未找到 go"
command -v tar >/dev/null 2>&1 || die "未找到 tar"
[ -f "${ROOT_DIR}/scripts/get_version.sh" ] || die "缺少 scripts/get_version.sh"
[ -f "${ROOT_DIR}/.env.lite.example" ] || die "缺少 .env.lite.example"
[ -f "${ROOT_DIR}/docs/LITE-KB.md" ] || die "缺少 docs/LITE-KB.md（发行包 README 来源）"
[ -f "${ROOT_DIR}/config/config.yaml" ] || die "缺少 config/config.yaml"
[ -d "${ROOT_DIR}/migrations/sqlite" ] || die "缺少 migrations/sqlite"

# ── Step 1: 前端 ─────────────────────────────────────────────────────────
if [ "${SKIP_FRONTEND:-0}" = "1" ]; then
    log "跳过前端构建（SKIP_FRONTEND=1）"
    [ -f "${web_dir}/index.html" ] || die "SKIP_FRONTEND=1 但根目录 web/index.html 不存在"
else
    command -v npm >/dev/null 2>&1 || die "未找到 npm（构建前端需要 Node.js）"
    [ -f "${frontend_dir}/package.json" ] || die "缺少 frontend/package.json"
    log "构建前端（base=/kb-proxy/，KB-only 构建标记）"
    (
        cd "${frontend_dir}"
        if [ ! -d node_modules ]; then
            npm ci --prefer-offline
        fi
        VITE_BASE_PATH=/kb-proxy/ VITE_KB_ONLY=1 npm run build
    )
    rm -rf "${web_dir}"
    cp -R "${frontend_dir}/dist" "${web_dir}"
    [ -f "${web_dir}/index.html" ] || die "前端构建完成但未生成 web/index.html"
    if grep -q '/msys64/' "${web_dir}/index.html" || ! grep -q '"/kb-proxy/' "${web_dir}/index.html"; then
        die "前端 base path 不是 /kb-proxy/：$(grep -o 'src="[^"]*"' "${web_dir}/index.html" | head -1)"
    fi
fi

# ── Step 2: anydoc 静态库 ────────────────────────────────────────────────
if [ ! -f "${anydoc_lib}" ]; then
    if [ "${SKIP_ANYDOC:-0}" = "1" ]; then
        die "SKIP_ANYDOC=1 但 anydoc 静态库不存在: ${anydoc_lib}（请去掉 SKIP_ANYDOC 先构建）"
    fi
    if [ -n "${anydoc_target}" ]; then
        log "构建 anydoc 静态库（target=${anydoc_target}）"
        TARGET="${anydoc_target}" bash "${ROOT_DIR}/scripts/build-anydoc-lib.sh"
    else
        log "构建 anydoc 静态库"
        bash "${ROOT_DIR}/scripts/build-anydoc-lib.sh"
    fi
fi
[ -f "${anydoc_lib}" ] || die "anydoc 静态库仍不存在: ${anydoc_lib}"

# ── Step 3: 后端 ─────────────────────────────────────────────────────────
# get_version.sh 的 ldflags 会用 $EDITION 注入 handler.Edition，因此这里先
# 导出 lite，避免重复追加同一个 -X。
export EDITION=lite

# Windows 上 cgo 必须有 MinGW GCC。CC 未设置时用 PATH 里的 gcc；缺失就立即
# 报清楚，而不是让 go build 在链接 Rust 归档时才抛出难懂的错误。
if [ "${os_family}" = "windows" ]; then
    cc_bin="${CC:-gcc}"
    command -v "${cc_bin}" >/dev/null 2>&1 \
        || die "未找到 C 编译器 ${cc_bin}（Windows 构建需要 MinGW GCC，例如 MSYS2 的 mingw-w64-x86_64-gcc）"
    export CC="${cc_bin}"
fi
export CGO_ENABLED=1
# Windows' MinGW GCC does not always put its own prefix/include on the cgo
# compile line; sqlite-vec includes plain "sqlite3.h". Derive the include dir
# from the resolved CC so an MSYS2/standalone MinGW install both work.
cgo_cflags="-Wno-deprecated-declarations"
if [ -n "${CGO_CFLAGS:-}" ]; then
    cgo_cflags="${cgo_cflags} ${CGO_CFLAGS}"
fi
if [ "${os_family}" = "windows" ]; then
    cc_path="$(command -v "${CC:-gcc}" 2>/dev/null || true)"
    if [ -n "${cc_path}" ]; then
        cc_dir="$(cd "$(dirname "${cc_path}")" && pwd)"
        include_dir=""
        # The runner may put a preinstalled C:\mingw64/bin ahead of MSYS2's
        # toolchain; sqlite3.h then lives under the MSYS2 prefix, not the active
        # GCC's sibling include/. Accept either, preferring the active GCC.
        msys_root="${MSYS2_ROOT:-}"
        if [ -n "${msys_root}" ] && command -v cygpath >/dev/null 2>&1; then
            msys_root="$(cygpath -u "${msys_root}")"
        fi
        for candidate in "${cc_dir}/../include" ${msys_root:+"${msys_root}/mingw64/include" "${msys_root}/ucrt64/include"} /c/msys64/mingw64/include /c/msys64/ucrt64/include C:/msys64/mingw64/include C:/msys64/ucrt64/include; do
            candidate="$(cd "${candidate}" 2>/dev/null && pwd || true)"
            if [ -n "${candidate}" ] && [ -f "${candidate}/sqlite3.h" ]; then
                include_dir="${candidate}"
                break
            fi
        done
        [ -n "${include_dir}" ] || die "找不到 sqlite3.h（安装 mingw-w64-x86_64-sqlite3）"
        if command -v cygpath >/dev/null 2>&1; then
            include_dir="$(cygpath -m "${include_dir}")"
        fi
        cgo_cflags="${cgo_cflags} -I${include_dir}"
    fi
fi
export CGO_CFLAGS="${cgo_cflags}"
# 系统 go 可能较旧；anydoc 的 cgo 链接要求 Go 1.26。
export GOTOOLCHAIN="${GOTOOLCHAIN:-go1.26.0}"

eval "$(bash ./scripts/get_version.sh env)"
build_version="${requested_version:-${VERSION}}"
ldflags="-w -s $(bash ./scripts/get_version.sh ldflags)"

# 兜底校验：若上游 get_version.sh 不再注入 Edition，则补上。
if [[ "${ldflags}" != *"handler.Edition=lite"* ]]; then
    ldflags="${ldflags} -X 'github.com/Tencent/WeKnora/internal/handler.Edition=lite'"
fi

# VERSION 覆盖：get_version.sh 固定读 VERSION 文件，这里改写已生成的 ldflag。
if [ -n "${requested_version}" ]; then
    escaped_version="${build_version//&/\\&}"
    ldflags=$(printf '%s' "${ldflags}" | sed -E \
        "s#-X 'github\.com/Tencent/WeKnora/internal/handler\.Version=[^']*'#-X 'github.com/Tencent/WeKnora/internal/handler.Version=${escaped_version}'#")
    # 若上游 ldflags 结构变化导致替换未命中，则直接追加（linker 以后者为准）。
    if [[ "${ldflags}" != *"handler.Version=${build_version}"* ]]; then
        ldflags="${ldflags} -X 'github.com/Tencent/WeKnora/internal/handler.Version=${build_version}'"
    fi
fi

log "构建后端（version=${build_version}，tags=sqlite_fts5,anydoc,kb_only，go=${GOTOOLCHAIN}）"
mkdir -p "${out_dir}"
go build -tags "sqlite_fts5,anydoc,kb_only" -ldflags="${ldflags}" -o "${binary}" ./cmd/server

# ── Step 4: 组装发行目录 ─────────────────────────────────────────────────
log "组装发行目录 ${stage_dir}"
rm -rf "${stage_dir}"
mkdir -p "${stage_dir}/web" "${stage_dir}/config" "${stage_dir}/migrations/sqlite" "${stage_dir}/tessdata"
install_exec "${binary}" "${stage_dir}/${bin_name}"
cp -R "${web_dir}/." "${stage_dir}/web/"
cp -R "${ROOT_DIR}/config/." "${stage_dir}/config/"
cp -R "${ROOT_DIR}/migrations/sqlite/." "${stage_dir}/migrations/sqlite/"
cp "${ROOT_DIR}/.env.lite.example" "${stage_dir}/.env.lite.example"
cp "${ROOT_DIR}/docs/LITE-KB.md" "${stage_dir}/README.md"

# 包内 tessdata/ 与可执行文件同级：运行时自动发现，无需任何环境变量。
log "嵌入 tessdata_best（${tessdata_source}）"
install_tessdata_pack chi_sim 4fef2d1306c8e87616d4d3e4c6c67faf5d44be3342290cf8f2f0f6e3aa7e735b
install_tessdata_pack eng 8280aed0782fe27257a68ea10fe7ef324ca0f8d85bd2fd145d1c2b560bcb66ba

# 包内 VERSION 与二进制版本保持一致：默认原样拷贝根 VERSION；
# 显式 VERSION= 覆盖时写入实际构建版本，避免清单与二进制不符。
if [ -n "${requested_version}" ]; then
    printf '%s\n' "${build_version}" > "${stage_dir}/VERSION"
else
    cp "${version_file}" "${stage_dir}/VERSION"
fi

# ── Step 5: 打包 + 校验和 ────────────────────────────────────────────────
log "生成 ${tarball##*/}"
rm -f "${tarball}" "${tarball}.sha256"
tar -czf "${tarball}" -C "${out_dir}" "${pkg_name}"
printf '%s  %s\n' "$(file_sha256 "${tarball}")" "$(basename "${tarball}")" > "${tarball}.sha256"

size_human=$(du -h "${tarball}" | cut -f1)
size_bytes=$(stat -c %s "${tarball}" 2>/dev/null || wc -c < "${tarball}")

# release.json 供托管安装器按 platform + URL + sha256 拉取校验；CI 用
# scripts/merge-release-json.py 把各平台片段合并成一份完整清单。
release_version=$(head -n1 "${stage_dir}/VERSION" | tr -d '\r')
release_sha=$(awk 'NR==1 {print $1}' "${tarball}.sha256")
release_asset="${pkg_name}-${platform}.tar.gz"
release_base_url="${RELEASE_BASE_URL:-https://github.com/yabo083/weknora-lite-kb/releases/download/v${release_version}}"
release_url="${release_base_url%/}/${release_asset}"
[ -n "${release_version}" ] || die "包内 VERSION 为空"
[ -n "${release_sha}" ] || die "无法从 ${tarball}.sha256 解析 sha256"
[ -n "${min_plugin_version}" ] || die "MIN_PLUGIN_VERSION 为空"
manifest="$(cat <<EOF
{
  "version": "${release_version}",
  "minPluginVersion": "${min_plugin_version}",
  "platforms": {
    "${platform}": {
      "url": "${release_url}",
      "sha256": "${release_sha}",
      "size": ${size_bytes}
    }
  }
}
EOF
)"
printf '%s\n' "${manifest}" > "${out_dir}/release-${platform}.json"
printf '%s\n' "${manifest}" > "${out_dir}/release.json"

echo ""
echo "=== Done (${platform}) ==="
echo "  binary : dist/${bin_name}"
echo "  package: dist/${release_asset} (${size_human}, ${size_bytes} bytes)"
echo "  sha256 : dist/${release_asset}.sha256"
echo "  manifest: dist/release-${platform}.json (also dist/release.json)"
