package native

import (
	"fmt"
	"strings"

	digest "laz/internal/common/digest"
	agentprovisioning "laz/internal/server/agent/provisioning"
)

type awgPackage struct {
	Version string
	URL     string
	SHA256  digest.SHA256
}

func mustPackageHash(value string) digest.SHA256 {
	hash, err := digest.ParseSHA256(value)
	if err != nil {
		panic(err)
	}
	return hash
}

type awgPlatform struct {
	Release string
	Tools   awgPackage
	DKMS    awgPackage
}

// Published PPA packages are pinned independently for each Ubuntu release.
var awgPlatforms = []awgPlatform{
	{Release: "24.04", Tools: awgPackage{
		Version: "1.0.20210914-0~202608130144+ee0f0a9~ubuntu24.04.1",
		URL:     "https://ppa.launchpadcontent.net/amnezia/ppa/ubuntu/pool/main/a/amneziawg/amneziawg-tools_1.0.20210914-0~202608130144+ee0f0a9~ubuntu24.04.1_amd64.deb",
		SHA256:  mustPackageHash("2c924076be2ba217eea04f9693291f01c5307a9be5aeee60d04525a50ff2804f"),
	}, DKMS: awgPackage{
		Version: "1.0.0-0~202611131433+63ed35d~ubuntu24.04.1",
		URL:     "https://ppa.launchpadcontent.net/amnezia/ppa/ubuntu/pool/main/a/amneziawg-linux-kmod/amneziawg-dkms_1.0.0-0~202611131433+63ed35d~ubuntu24.04.1_all.deb",
		SHA256:  mustPackageHash("b3c9562e9265015dd883556e5450b38a931058fe4921e18ad14655e7433f3546"),
	}},
	{Release: "26.04", Tools: awgPackage{
		Version: "1.0.20210914-0~202609140833+ee0f0a9~ubuntu26.04.1",
		URL:     "https://ppa.launchpadcontent.net/amnezia/ppa/ubuntu/pool/main/a/amneziawg/amneziawg-tools_1.0.20210914-0~202609140833+ee0f0a9~ubuntu26.04.1_amd64.deb",
		SHA256:  mustPackageHash("b4832405e4e82c02ce5cc70151ee02c23f1a9cfe3ab078b8c5f3579a9213e4e0"),
	}, DKMS: awgPackage{
		Version: "1.0.0-0~202611131435+63ed35d~ubuntu26.04.1",
		URL:     "https://ppa.launchpadcontent.net/amnezia/ppa/ubuntu/pool/main/a/amneziawg-linux-kmod/amneziawg-dkms_1.0.0-0~202611131435+63ed35d~ubuntu26.04.1_all.deb",
		SHA256:  mustPackageHash("a7bc2ed12fc42306fc39724bb731805db040fb8fc1ca42996cf37cc8d99fe9fb"),
	}},
}

func awgSelectPlatformScript() string {
	var out strings.Builder
	out.WriteString(". /etc/os-release\ncase \"$ID:$VERSION_ID:$(dpkg --print-architecture)\" in\n")
	for _, platform := range awgPlatforms {
		fmt.Fprintf(&out, "ubuntu:%s:amd64)\n", platform.Release)
		for _, entry := range []struct {
			name string
			pkg  awgPackage
		}{{"tools", platform.Tools}, {"dkms", platform.DKMS}} {
			fmt.Fprintf(&out, "%s_version=%s\n%s_url=%s\n%s_sha256=%s\n", entry.name, agentprovisioning.ShellQuote(entry.pkg.Version), entry.name, agentprovisioning.ShellQuote(entry.pkg.URL), entry.name, agentprovisioning.ShellQuote(entry.pkg.SHA256.String()))
		}
		out.WriteString(";;\n")
	}
	out.WriteString("*) echo UNSUPPORTED_OS >&2; exit 1;;\nesac\n")
	return out.String()
}

// Requirements are evaluated by the same package planner as other protocols.
var Dependencies = []agentprovisioning.Dependency{
	{Package: "dkms", Commands: []string{"dkms"}},
	{Package: "build-essential", Commands: []string{"make", "gcc"}},
	{Package: agentprovisioning.RunningKernelHeaders},
	{Package: "iptables", Commands: []string{"iptables", "ip6tables"}},
	{Package: "ipset", Commands: []string{"ipset"}},
	{Package: "kmod", Commands: []string{"modprobe"}},
}
