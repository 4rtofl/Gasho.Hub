//! Who may connect at all, by source address (netallow.ts of the TypeScript gasho-hub). Registration (auth.rs) decides
//! what they may do.
use std::net::IpAddr;

use ipnet::IpNet;

/// This machine and private LAN ranges (IPv4 private and link-local, IPv6 ULA and link-local).
pub const LAN_NETS: &[&str] = &[
    "127.0.0.0/8",
    "::1/128",
    "10.0.0.0/8",
    "172.16.0.0/12",
    "192.168.0.0/16",
    "169.254.0.0/16",
    "fc00::/7",
    "fe80::/10",
];

/// Tailscale's address ranges, for global access through Tailscale.
pub const TAILSCALE_NETS: &[&str] = &["100.64.0.0/10", "fd7a:115c:a1e0::/48"];

/// GASHO_ALLOW_NETS: CIDRs separated by commas, and the aliases "lan" and "tailscale". Unset or empty is "lan".
pub fn parse_nets(spec: Option<&str>) -> Vec<String> {
    let lan = || LAN_NETS.iter().map(|s| (*s).to_owned()).collect::<Vec<_>>();
    let Some(spec) = spec.filter(|s| !s.trim().is_empty()) else {
        return lan();
    };
    let mut out = Vec::new();
    for part in spec.split(',').map(str::trim).filter(|s| !s.is_empty()) {
        match part {
            "lan" => out.extend(lan()),
            "tailscale" => out.extend(TAILSCALE_NETS.iter().map(|s| (*s).to_owned())),
            _ => out.push(part.to_owned()),
        }
    }
    out
}

#[derive(Clone, Debug)]
pub struct AllowList(Vec<IpNet>);

impl AllowList {
    /// # Errors
    ///
    /// With the message of the TypeScript gasho-hub, for a network that is not one.
    pub fn new(nets: &[String]) -> Result<Self, String> {
        let mut list = Vec::new();
        for cidr in nets {
            let (addr, prefix) = match cidr.split_once('/') {
                Some((a, p)) => (a, Some(p)),
                None => (cidr.as_str(), None),
            };
            let addr: IpAddr = addr
                .parse()
                .map_err(|_| format!("GASHO_ALLOW_NETS: not an IP network: {cidr}"))?;
            let max = if addr.is_ipv4() { 32 } else { 128 };
            let prefix = match prefix {
                None => max,
                Some(p) => p
                    .parse::<u8>()
                    .ok()
                    .filter(|p| *p <= max)
                    .ok_or_else(|| format!("GASHO_ALLOW_NETS: bad prefix: {cidr}"))?,
            };
            list.push(IpNet::new(addr, prefix).map_err(|_| format!("GASHO_ALLOW_NETS: bad prefix: {cidr}"))?);
        }
        Ok(Self(list))
    }

    /// Whether `addr` may connect. An IPv4 address mapped into IPv6 ("::ffff:192.168.1.5") counts as the IPv4 one.
    pub fn allows(&self, addr: IpAddr) -> bool {
        let addr = normalize(addr);
        self.0.iter().any(|net| net.contains(&addr))
    }
}

/// "::ffff:192.168.1.5" is 192.168.1.5.
pub fn normalize(addr: IpAddr) -> IpAddr {
    match addr {
        IpAddr::V6(v6) => v6.to_ipv4_mapped().map_or(addr, IpAddr::V4),
        v4 => v4,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn lan_by_default_and_aliases() {
        let lan = AllowList::new(&parse_nets(None)).unwrap();
        assert!(lan.allows("127.0.0.1".parse().unwrap()));
        assert!(lan.allows("::ffff:192.168.1.5".parse().unwrap()));
        assert!(lan.allows("fe80::1".parse().unwrap()));
        assert!(!lan.allows("8.8.8.8".parse().unwrap()));
        assert!(!lan.allows("100.100.1.1".parse().unwrap()));
        let ts = AllowList::new(&parse_nets(Some("tailscale, 8.8.8.8"))).unwrap();
        assert!(ts.allows("100.100.1.1".parse().unwrap()));
        assert!(ts.allows("8.8.8.8".parse().unwrap()));
        assert!(!ts.allows("127.0.0.1".parse().unwrap()));
    }

    #[test]
    fn bad_networks_are_refused() {
        assert_eq!(
            AllowList::new(&["nope".into()]).unwrap_err(),
            "GASHO_ALLOW_NETS: not an IP network: nope"
        );
        assert_eq!(
            AllowList::new(&["10.0.0.0/x".into()]).unwrap_err(),
            "GASHO_ALLOW_NETS: bad prefix: 10.0.0.0/x"
        );
    }

    /// apps/hub/test/auth.test.ts:39 (4rtofl/Gasho 3cbef57). A peer's address comes as an `IpAddr`, without the zone
    /// ("fe80::1%eth0") Node.js gives; a request without one is refused before the list is asked (serve.rs).
    #[test]
    fn allow_list_lan_by_default_tailscale_on_request_public_addresses_refused() {
        let ip = |a: &str| a.parse::<IpAddr>().unwrap();
        let lan = AllowList::new(&parse_nets(None)).unwrap();
        for a in [
            "127.0.0.1",
            "::1",
            "::ffff:192.168.1.5",
            "192.168.1.5",
            "10.1.2.3",
            "172.20.0.1",
            "fe80::1",
            "fd00::1",
        ] {
            assert!(lan.allows(ip(a)), "{a}");
        }
        for a in ["8.8.8.8", "::ffff:1.1.1.1", "2001:db8::1", "100.64.1.1", "172.32.0.1"] {
            assert!(!lan.allows(ip(a)), "{a}");
        }
        let with_tailscale = AllowList::new(&parse_nets(Some("lan,tailscale"))).unwrap();
        assert!(with_tailscale.allows(ip("100.101.102.103")));
        let custom = AllowList::new(&parse_nets(Some("192.168.10.0/24"))).unwrap();
        assert!(custom.allows(ip("192.168.10.9")));
        assert!(!custom.allows(ip("127.0.0.1")));
        assert!(AllowList::new(&["not-an-ip/8".into()]).is_err());
        assert_eq!(normalize(ip("::ffff:10.0.0.1")), ip("10.0.0.1"));
    }
}
