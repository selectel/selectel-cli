# Installation

## Homebrew (macOS)

```bash
brew install --cask selectel/tap/selectel-cli
```

Shell completion for zsh, bash and fish is installed with the cask.

The binary is not notarized, so macOS blocks its first start. Allow it once,
and again after every `brew upgrade`:

```bash
xattr -d com.apple.quarantine "$(brew --prefix)/bin/selectel"
```

or run `selectel`, then choose **Open Anyway** in System Settings →
Privacy & Security and run it again.

## Download

Download two files for your platform from the
[Releases](https://github.com/selectel/selectel-cli/releases) page:

* the archive `selectel-cli_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows),
  for example `selectel-cli_0.1.0_darwin_arm64.tar.gz`;
* the checksum file `selectel-cli_<version>_SHA256SUMS`.

`uname -sm` prints your OS and architecture: `arm64`/`aarch64` means `arm64`,
`x86_64` means `amd64`.

## Verify the checksum

```bash
VERSION=0.1.0 OS=darwin ARCH=arm64     # adjust to the downloaded files
ARCHIVE=selectel-cli_${VERSION}_${OS}_${ARCH}.tar.gz

grep " ${ARCHIVE}\$" selectel-cli_${VERSION}_SHA256SUMS | shasum -a 256 -c -
# selectel-cli_0.1.0_darwin_arm64.tar.gz: OK
```

On Linux, use `sha256sum -c -` instead of `shasum -a 256 -c -`.

Optionally, verify that the checksum file was signed by the release key
(download `selectel-cli_<version>_SHA256SUMS.sig` and import the public key first):

```bash
gpg --verify selectel-cli_${VERSION}_SHA256SUMS.sig selectel-cli_${VERSION}_SHA256SUMS
# gpg: Good signature from ...
```

## Install the binary

System-wide:

```bash
tar -xzf "$ARCHIVE" selectel
sudo install -m 0755 selectel /usr/local/bin/selectel
```

Current user only:

```bash
mkdir -p ~/.local/bin
tar -xzf "$ARCHIVE" selectel
install -m 0755 selectel ~/.local/bin/selectel
export PATH="$HOME/.local/bin:$PATH"    # add to ~/.zshrc if needed
```

The macOS binary is not notarized. If the first start is blocked, remove the
quarantine mark:

```bash
xattr -d com.apple.quarantine /usr/local/bin/selectel
```

On Windows, unpack the `.zip` and put `selectel.exe` into a directory on `PATH`.

Check the installation:

```bash
selectel version
```

## Shell completion

Archives contain ready-made completion files in `completions/`.
Alternatively, generate them with `selectel completion <shell>`.

### Zsh

```bash
mkdir -p ~/.zsh/completions
selectel completion zsh > ~/.zsh/completions/_selectel
```

In `~/.zshrc`, add the directory to `fpath` **before** `compinit` runs:

```zsh
fpath=(~/.zsh/completions $fpath)
autoload -Uz compinit && compinit
```

Open a new shell and try `selectel mks <Tab>`.

* Homebrew zsh: write the file to `"$(brew --prefix)/share/zsh/site-functions/_selectel"`.
* Oh My Zsh: write the file to `~/.oh-my-zsh/completions/_selectel`.
* Current session only: `source <(selectel completion zsh)`.

Regenerate the file after upgrading. If changes are not picked up, run
`rm -f ~/.zcompdump* && exec zsh`.

### Other shells

Bash, fish and PowerShell are supported: see `selectel completion <shell> --help`.

## Building from source

See [CONTRIBUTING.md](../CONTRIBUTING.md#building).
