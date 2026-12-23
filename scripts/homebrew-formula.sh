#!/bin/sh
# Writes the Homebrew formula of one trady release to stdout, from the
# release's checksums.txt. The release workflow runs it on every tag that is
# the highest version and pushes the result to sgnd/homebrew-tap
# (Formula/trady.rb).
# Usage: scripts/homebrew-formula.sh vX.Y.Z dist/checksums.txt
set -eu

tag=$1
sums=$2
# the tag goes into URLs and Ruby strings: nothing but vX.Y.Z
# (awk matches the whole value: grep would pass a second line after a good one)
TAG=$tag awk 'BEGIN { exit ENVIRON["TAG"] !~ /^v[0-9]+\.[0-9]+\.[0-9]+$/ }' || {
  echo "homebrew-formula: $tag is not vX.Y.Z" >&2
  exit 2
}

# sha prints the SHA-256 of one archive, as checksums.txt names it.
# (the test reads the whole value: grep would pass a second sum line when
# checksums.txt names the archive twice; the hex digits are listed, because
# a range such as a-f can take in upper case in some locales)
sha() {
  s=$(awk -v f="$1" '$2 == f { print $1 }' "$sums")
  if [ ${#s} -eq 64 ]; then
    case $s in
    *[!0123456789abcdef]*) ;;
    *)
      echo "$s"
      return
      ;;
    esac
  fi
  echo "homebrew-formula: $sums has no SHA-256 for $1" >&2
  exit 1
}

base="https://github.com/sgnd/trady/releases/download/$tag"
darwin_arm64=$(sha trady_darwin_arm64.tar.gz)
darwin_amd64=$(sha trady_darwin_amd64.tar.gz)
linux_arm64=$(sha trady_linux_arm64.tar.gz)
linux_amd64=$(sha trady_linux_amd64.tar.gz)

cat <<EOF
# Written by the release workflow of sgnd/trady (scripts/homebrew-formula.sh)
# from the checksums.txt of $tag. Do not edit by hand.
class Trady < Formula
  desc "Turn long recordings into short captioned clips on your own machine"
  homepage "https://github.com/sgnd/trady"
  license "AGPL-3.0-only"

  on_macos do
    on_arm do
      url "$base/trady_darwin_arm64.tar.gz"
      sha256 "$darwin_arm64"
    end
    on_intel do
      url "$base/trady_darwin_amd64.tar.gz"
      sha256 "$darwin_amd64"
    end
  end

  on_linux do
    on_arm do
      url "$base/trady_linux_arm64.tar.gz"
      sha256 "$linux_arm64"
    end
    on_intel do
      url "$base/trady_linux_amd64.tar.gz"
      sha256 "$linux_amd64"
    end
  end

  def install
    bin.install "trady"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/trady version")
  end
end
EOF
