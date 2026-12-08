#!/usr/bin/env bash
# Build the anydoc static archive that the `anydoc` build tag links.
#
# The archive is a Rust build artifact (~30 MB), so it is neither committed nor
# downloaded: this script builds it from third_party/anydoc-go, which pins the
# published anydoc crate, and drops it where cgo looks for it.
#
# Usage:
#   scripts/build-anydoc-lib.sh              # host platform
#   TARGET=aarch64-unknown-linux-musl scripts/build-anydoc-lib.sh
#   TARGET=x86_64-pc-windows-gnu scripts/build-anydoc-lib.sh   # MSYS2/MinGW64
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
crate_dir="$repo_root/third_party/anydoc-go"

if ! command -v cargo >/dev/null 2>&1; then
  echo "error: cargo not found. Install Rust (https://rustup.rs) to build the anydoc archive." >&2
  exit 1
fi

# The Rust target triple decides the archive; the directory name mirrors what
# the cgo LDFLAGS in third_party/anydoc-go expect for that platform.
target=${TARGET:-$(rustc -vV | sed -n 's/^host: //p')}
case "$target" in
  x86_64-apple-darwin) lib_dir=darwin_amd64 ;;
  aarch64-apple-darwin) lib_dir=darwin_arm64 ;;
  x86_64-pc-windows-msvc) lib_dir=windows_amd64 ;;
  x86_64-pc-windows-gnu) lib_dir=windows_amd64 ;;
  x86_64-unknown-linux-gnu) lib_dir=linux_amd64_gnu ;;
  aarch64-unknown-linux-gnu) lib_dir=linux_arm64_gnu ;;
  x86_64-unknown-linux-musl) lib_dir=linux_amd64_musl ;;
  aarch64-unknown-linux-musl) lib_dir=linux_arm64_musl ;;
  *)
    echo "error: unsupported target '$target'." >&2
    echo "Supported: {x86_64,aarch64}-{apple-darwin,unknown-linux-{gnu,musl}}, x86_64-pc-windows-{msvc,gnu}" >&2
    exit 1
    ;;
esac

case "$target" in
  *windows-msvc) lib_name=anydoc_go.lib ;;
  *) lib_name=libanydoc_go.a ;;
esac

# The Windows GNU target is what cgo can consume: rustc emits COFF objects and
# Go links them with MinGW GCC, whereas the msvc archive needs MSVC's link.exe.
# rustc looks for the triplet-prefixed driver, but MSYS2 users often only have
# the plain `gcc` on PATH, so resolve whichever exists and hand the same driver
# to cargo's target linker and to any C build scripts in the dependency tree.
configure_windows_gnu_toolchain() {
  local cc="${CC:-}"
  if [ -z "$cc" ]; then
    local candidate
    for candidate in x86_64-w64-mingw32-gcc gcc; do
      if command -v "$candidate" >/dev/null 2>&1; then
        cc="$candidate"
        break
      fi
    done
  fi
  if [ -z "$cc" ] || ! command -v "$cc" >/dev/null 2>&1; then
    echo "error: target $target needs a MinGW GCC driver (MSYS2: pacman -S mingw-w64-x86_64-gcc)" >&2
    exit 1
  fi
  export CC="$cc"
  if [ -z "${CXX:-}" ]; then
    local cxx="${cc%gcc}g++"
    if command -v "$cxx" >/dev/null 2>&1; then
      export CXX="$cxx"
    fi
  fi
  export CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER="$cc"
}

if [ "$target" = "x86_64-pc-windows-gnu" ]; then
  configure_windows_gnu_toolchain
fi

# A missing rustup target only surfaces as a "can't find crate for `std`"
# hundreds of log lines into cargo; name the one-line fix instead.
if command -v rustup >/dev/null 2>&1; then
  installed_targets="$(rustup target list --installed 2>/dev/null || true)"
  if [ -n "$installed_targets" ] && ! printf '%s\n' "$installed_targets" | grep -qx "$target"; then
    echo "error: rustup target $target is not installed. Run: rustup target add $target" >&2
    exit 1
  fi
fi

# The crate version to patch is read from Cargo.toml rather than repeated here,
# so an upgrade is a one-line change to the `anydoc = "=X.Y.Z"` pin.
anydoc_version=$(sed -n 's/^anydoc = "=\([0-9][^"]*\)".*/\1/p' "$crate_dir/Cargo.toml" | head -1)
if [ -z "$anydoc_version" ]; then
  echo "error: no pinned 'anydoc = \"=X.Y.Z\"' dependency in $crate_dir/Cargo.toml" >&2
  exit 1
fi

# Include a patch revision so changes to our patches invalidate existing copies
# even when the upstream anydoc version stays the same.
anydoc_patch_id="$anydoc_version-zip9-v1"

# Copy the pinned version, expose the official serializer, and upgrade zip to
# the fixed major version (upstream anydoc 0.2.4 still requires zip ^8.6.0).
prepare_patched_anydoc() {
  local dest="$crate_dir/patched-anydoc"
  # The marker records the upstream version and patch revision: after a bump the
  # copy left by the previous build is the wrong crate, and reusing it would
  # fail deep inside cargo's patch resolution instead of here. Cargo.toml is
  # required too: a truncated leftover with only the marker would otherwise
  # skip the copy and fail with "failed to read .../Cargo.toml".
  if [ -f "$dest/.weknora-patched" ] && [ "$(cat "$dest/.weknora-patched")" = "$anydoc_patch_id" ] && [ -f "$dest/Cargo.toml" ]; then
    return
  fi

  local src=""
  local cargo_home="${CARGO_HOME:-$HOME/.cargo}"
  src=$(find "$cargo_home/registry/src" -maxdepth 2 -type d -name "anydoc-$anydoc_version" 2>/dev/null | head -1 || true)

  if [ -z "$src" ]; then
    local tarball="$crate_dir/.anydoc-$anydoc_version.crate"
    echo "Fetching anydoc $anydoc_version to patch document_to_markdown into the public API"
    if ! curl -fsSL "https://rsproxy.cn/api/v1/crates/anydoc/$anydoc_version/download" -o "$tarball"; then
      curl -fsSL "https://static.crates.io/crates/anydoc/anydoc-$anydoc_version.crate" -o "$tarball"
    fi
    local unpack="$crate_dir/.anydoc-unpack"
    rm -rf "$unpack"
    mkdir -p "$unpack"
    tar -xzf "$tarball" -C "$unpack"
    src=$(find "$unpack" -maxdepth 1 -type d -name "anydoc-$anydoc_version" | head -1)
    if [ -z "$src" ]; then
      echo "error: unpacked anydoc-$anydoc_version crate is missing" >&2
      exit 1
    fi
  fi

  rm -rf "$dest"
  cp -R "$src" "$dest"
  if ! grep -q '^use render::markdown::document_to_markdown;$' "$dest/src/lib.rs"; then
    echo "error: anydoc $anydoc_version lib.rs no longer has the expected document_to_markdown import" >&2
    exit 1
  fi
  sed -i.bak 's/^use render::markdown::document_to_markdown;/pub use render::markdown::document_to_markdown;/' "$dest/src/lib.rs"
  rm -f "$dest/src/lib.rs.bak"
  # RUSTSEC-2026-0367/0368/0369 have no fix in zip 8.x. Only change zip's
  # version, preserving its deflate feature and disabled default features.
  # Fail on upstream manifest changes rather than silently leaving zip unpatched.
  if ! awk '
    /^\[/ { in_zip = ($0 == "[dependencies.zip]") }
    in_zip && /^version = / {
      if ($0 != "version = \"8.6.0\"") exit 1
      $0 = "version = \"9\""
      patched++
    }
    { print }
    END { if (patched != 1) exit 1 }
  ' "$dest/Cargo.toml" > "$dest/Cargo.toml.tmp"; then
    echo "error: anydoc $anydoc_version no longer has the expected zip 8.6.0 dependency" >&2
    exit 1
  fi
  mv "$dest/Cargo.toml.tmp" "$dest/Cargo.toml"
  printf '%s\n' "$anydoc_patch_id" > "$dest/.weknora-patched"
  rm -rf "$crate_dir/.anydoc-unpack" "$crate_dir/.anydoc-$anydoc_version.crate"
}

# version.go is what the parser reports as `anydoc_version` on every parsed
# document, so a bump that misses it would mislabel the whole knowledge base.
go_version=$(sed -n 's/^const Version = "\([^"]*\)".*/\1/p' "$crate_dir/version.go" | head -1)
if [ "$go_version" != "$anydoc_version" ]; then
  echo "error: version.go says '$go_version' but Cargo.toml pins anydoc '$anydoc_version'." >&2
  echo "Bump both: the Go constant is the version WeKnora records for parsed documents." >&2
  exit 1
fi

echo "Building anydoc $anydoc_version archive for $target"
prepare_patched_anydoc

# --locked: build exactly the dependency versions in the committed Cargo.lock.
# That lockfile is what pins the patched pdf-inspector/lopdf, so a silent
# resolver drift must fail the build rather than ship an unaudited tree.
cargo build --release --locked --manifest-path "$crate_dir/Cargo.toml" --target "$target"

# Newer rustc stable embeds LLVM bitcode sections (.llvmbc, .llvmcmd, ...) in
# the staticlib. Go 1.26 refuses to link an archive that carries them — they
# are only useful for cross-language LTO, which this cgo link does not use —
# and it reports one section per run. Strip every .llvm* section before cgo
# consumes the archive, so the build does not depend on which rustc `stable`
# resolves to that day.
# Windows GNU archives contain PE/COFF objects; GNU readelf only understands
# ELF and silently prints nothing for them. Use objdump (COFF-aware) to discover
# bitcode sections and objcopy to remove them, then rebuild the archive index.
strip_windows_coff_lto_sections() {
  local lib="$1" objcopy_bin objdump_bin ranlib_bin tmp sections section
  objcopy_bin=$(command -v x86_64-w64-mingw32-objcopy || command -v objcopy || true)
  objdump_bin=$(command -v x86_64-w64-mingw32-objdump || command -v objdump || true)
  ranlib_bin=$(command -v x86_64-w64-mingw32-ranlib || command -v ranlib || true)
  if [ -z "$objcopy_bin" ] || [ -z "$objdump_bin" ] || [ -z "$ranlib_bin" ]; then
    echo "error: Windows package needs COFF-aware objcopy/objdump/ranlib" >&2
    exit 1
  fi
  sections=$("$objdump_bin" -h "$lib" 2>/dev/null | awk '$2 ~ /^[.]llvm|^[.]gnu[.]lto/ { print $2 }' | sort -u || true)
  tmp="${lib}.stripped"
  # Always try the two sections rustc emits for staticlibs; objcopy ignores
  # absent section names. Discovery above catches any future .llvm* variants.
  local args=(--remove-section=.llvmbc --remove-section=.llvmcmd)
  while IFS= read -r section; do
    [ -n "$section" ] || continue
    case "$section" in
      .llvmbc|.llvmcmd) ;;
      *) args+=(--remove-section="$section") ;;
    esac
  done <<< "$sections"
  "$objcopy_bin" "${args[@]}" "$lib" "$tmp" || { echo "error: objcopy failed to strip $lib" >&2; exit 1; }
  mv -f "$tmp" "$lib"
  "$ranlib_bin" "$lib"
  if "$objdump_bin" -h "$lib" 2>/dev/null | awk '$2 ~ /^[.]llvm|^[.]gnu[.]lto/ { found=1 } END { exit found ? 0 : 1 }'; then
    echo "error: LLVM/LTO sections remain in $lib" >&2
    "$objdump_bin" -h "$lib" | awk '$2 ~ /^[.]llvm|^[.]gnu[.]lto/' | head -n 20 >&2
    exit 1
  fi
}

strip_llvm_lto_sections() {
  local lib="$1"
  # binutils names differ per toolchain: MSYS2 exposes both readelf/objcopy and
  # the triplet-prefixed variants, and only the latter are guaranteed to be
  # COFF-aware for a windows-gnu archive.
  local readelf_bin objcopy_bin
  readelf_bin=$(command -v readelf || command -v x86_64-w64-mingw32-readelf || true)
  objcopy_bin=$(command -v objcopy || command -v x86_64-w64-mingw32-objcopy || true)
  # On the Windows runner the preinstalled C:\mingw64 precedes MSYS2 on PATH;
  # its binutils may not be COFF-aware. Prefer the MSYS2 toolchain explicitly.
  if [ -n "${MSYS2_ROOT:-}" ]; then
    local msys_bin
    msys_bin="$(cygpath -u "$MSYS2_ROOT" 2>/dev/null || printf '%s' "$MSYS2_ROOT")/mingw64/bin"
    [ -x "$msys_bin/readelf" ] && readelf_bin="$msys_bin/readelf"
    [ -x "$msys_bin/objcopy" ] && objcopy_bin="$msys_bin/objcopy"
  fi
  if [ -z "$readelf_bin" ] || [ -z "$objcopy_bin" ]; then
    case "$target" in
      *windows*) echo "error: Windows package needs MSYS2 readelf/objcopy to strip LLVM LTO sections" >&2; exit 1 ;;
      *) return 0 ;;
    esac
  fi
  local sections section
  sections=$("$readelf_bin" -S "$lib" 2>/dev/null | grep -oE '\.llvm[a-zA-Z0-9_]+' | sort -u || true)
  [ -n "$sections" ] || return 0
  while IFS= read -r section; do
    [ -n "$section" ] || continue
    if ! "$objcopy_bin" --remove-section="$section" "$lib" 2>/dev/null; then
      echo "error: could not strip $section from $lib" >&2
      exit 1
    fi
  done <<< "$sections"
  remaining=$("$readelf_bin" -S "$lib" 2>/dev/null | grep -oE '\.llvm[a-zA-Z0-9_]+' | sort -u || true)
  if [ -n "$remaining" ]; then
    echo "error: LLVM LTO sections still present after strip: $remaining" >&2
    exit 1
  fi
}

dest="$crate_dir/lib/$lib_dir"
mkdir -p "$dest"
cp "$crate_dir/target/$target/release/$lib_name" "$dest/$lib_name"
case "$target" in
  *windows-gnu) strip_windows_coff_lto_sections "$dest/$lib_name" ;;
  *) strip_llvm_lto_sections "$dest/$lib_name" ;;
esac

echo "Wrote $dest/$lib_name"
echo "Build WeKnora with the archive: go build -tags anydoc ./cmd/server"
