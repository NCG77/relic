class Relic < Formula
  desc "Git-first personal AI engineering brain for coding agents"
  homepage "https://github.com/NCG77/relic"
  version "0.1.1"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/NCG77/relic/releases/download/v#{version}/relic_v#{version}_darwin_arm64"
      sha256 "b3d6c49b4f4ee08b12f0cbfbc29cd8d416c48fd64d22b30e037b7ca10426097d"
    end

    on_intel do
      url "https://github.com/NCG77/relic/releases/download/v#{version}/relic_v#{version}_darwin_amd64"
      sha256 "78fd5df86f3b698ef02d57bfd2a5f29714bace90b10248d91cbbb15ae79f11ff"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/NCG77/relic/releases/download/v#{version}/relic_v#{version}_linux_arm64"
      sha256 "2f5ba32aa44d5ac164e10feab0bb83f760795cddbfe22449a10b9988702ea22b"
    end

    on_intel do
      url "https://github.com/NCG77/relic/releases/download/v#{version}/relic_v#{version}_linux_amd64"
      sha256 "c4348c2dfddce9daff01d9d91751edac92ad2b5749574cb5292978d33f8f602b"
    end
  end

  def install
    binary = Dir["relic_*"].first || "relic"
    bin.install binary => "relic"
  end

  test do
    assert_match "Usage:", shell_output("#{bin}/relic --help")
  end
end
