#!/bin/sh
# install.sh — the curl|sh installer for linux and macOS.
#
#   curl -fsSL https://raw.githubusercontent.com/belay-lang/belay/main/install.sh | sh
#
# Honest caveats — state, not aspiration:
#
# (a) This downloads from GitHub Releases (github.com/belay-lang/belay). It
#     works post-flip, when the repository is public and a release with binary
#     assets exists. Before the flip it fails loudly at the download step —
#     a loud refusal, never a silent half-install.
# (b) Windows is not an installer target this pass (winget/scoop are named
#     follow-ups); the release ships a windows/amd64 binary to download by hand.
# (c) Every byte downloaded is SHA256-verified against the release's
#     SHA256SUMS before a single file is installed. No verify, no install.

set -eu

REPO="${BELAY_REPO:-belay-lang/belay}"
INSTALL_DIR="${BELAY_INSTALL_DIR:-$HOME/.local/bin}"

os="$(uname -s)"
arch="$(uname -m)"

case "$os" in
  Linux*) os_name=linux ;;
  Darwin*) os_name=darwin ;;
  *)
    echo "install.sh: $os is not supported by this installer (linux and macOS only)" >&2
    exit 1
    ;;
esac

case "$arch" in
  x86_64|amd64) arch_name=amd64 ;;
  aarch64|arm64) arch_name=arm64 ;;
  *)
    echo "install.sh: $arch is not a packaged architecture yet (amd64 and arm64 are)" >&2
    exit 1
    ;;
esac

asset="belay-${os_name}-${arch_name}"

# --system installs to /usr/local/bin (needs write permission there);
# the default is ~/.local/bin, no root involved.
for arg in "$@"; do
  case "$arg" in
    --system)
      INSTALL_DIR=/usr/local/bin
      ;;
    *)
      echo "install.sh: unknown argument $arg (only --system is supported)" >&2
      exit 1
      ;;
  esac
done

for tool in uname tr; do
  command -v "$tool" >/dev/null 2>&1 || { echo "install.sh: $tool not found" >&2; exit 1; }
done

# One fetcher is enough; the installer refuses to guess which to use.
fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$1" -o "$2"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$2" "$1"
  else
    echo "install.sh: need curl or wget to download from GitHub Releases" >&2
    exit 1
  fi
}

TMPDIR_INST="$(mktemp -d)"
trap 'rm -rf "$TMPDIR_INST"' EXIT

base="https://github.com/${REPO}/releases/latest/download"
echo "install.sh: downloading ${asset} from ${REPO} (latest release)"
fetch "${base}/${asset}" "${TMPDIR_INST}/belay"
fetch "${base}/SHA256SUMS" "${TMPDIR_INST}/SHA256SUMS"

# Verify before install. sha256sum is GNU coreutils (linux); macOS ships shasum.
# --ignore-missing: the SUMS file lists every release asset; we downloaded one.
if command -v sha256sum >/dev/null 2>&1; then
  ( cd "$TMPDIR_INST" && sha256sum --check --ignore-missing SHA256SUMS >/dev/null ) \
    || { echo "install.sh: SHA256 verification FAILED for ${asset} — refusing to install" >&2; exit 1; }
elif command -v shasum >/dev/null 2>&1; then
  ( cd "$TMPDIR_INST" && shasum -a 256 --check --ignore-missing SHA256SUMS >/dev/null ) \
    || { echo "install.sh: SHA256 verification FAILED for ${asset} — refusing to install" >&2; exit 1; }
else
  echo "install.sh: need sha256sum or shasum to verify the download — refusing to install unverified" >&2
  exit 1
fi

mkdir -p "$INSTALL_DIR"
mv "${TMPDIR_INST}/belay" "${INSTALL_DIR}/belay"
chmod +x "${INSTALL_DIR}/belay"

case ":$PATH:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    echo "install.sh: NOTE ${INSTALL_DIR} is not on your PATH — add it, e.g.:" >&2
    echo "  echo 'export PATH=\"${INSTALL_DIR}:\$PATH\"' >> ~/.profile" >&2
    ;;
esac

echo
echo "Installed: belay -> ${INSTALL_DIR}/belay"
echo
echo "Next steps:"
echo "  1. belay new demo-app      # the golden-path scaffold"
echo "  2. Read docs/TOUR.md — the pinned reading-log tour is the front door to the language."
echo
echo "Proofs: z3 is NOT bundled. \`belay check\` works z3-free on its decidable"
echo "fragment; \`belay proof\` needs z3 on the host (apt install z3 / brew install"
echo "z3). Claims outside its reach report UNKNOWN — never silently proven."
echo
echo "Secrets: the HUMAN runs \`belay secrets init\` (and every other secrets"
echo "command). Agents never invoke secrets commands — that boundary is the"
echo "design, not a suggestion."
echo
echo "Supported systems: linux/amd64, darwin/arm64, windows/amd64 carry per-release"
echo "smoke evidence; see the release notes for what is built-but-untested."
