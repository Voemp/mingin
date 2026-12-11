package routing

import (
	"errors"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

var (
	ErrUnmatched = errors.New("目标未匹配任何接入点")
	ErrDisabled  = errors.New("目标应用已停用")
	ErrOffline   = errors.New("目标接入点未连接")
)

type Resource struct {
	AppID               string
	First, Last         netip.Addr
	Domain              string
	FirstPort, LastPort uint16
	Protocol            string
}

type Target struct {
	Host    string
	Port    uint16
	Network string
}

func ParseTarget(network, address string) (Target, error) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return Target{}, errors.New("目标地址无效")
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil || port == 0 {
		return Target{}, errors.New("目标端口无效")
	}
	host = normalize(host)
	if ip, err := netip.ParseAddr(host); err == nil && ip.Zone() == "" {
		host = ip.Unmap().String()
	} else if host == "" || strings.ContainsAny(host, ":/%?#@[]\\ \t\r\n\x00") {
		return Target{}, errors.New("目标主机名无效")
	}
	switch network {
	case "tcp", "tcp4", "tcp6":
		network = "tcp"
	case "udp", "udp4", "udp6":
		network = "udp"
	default:
		return Target{}, errors.New("目标协议不受支持")
	}
	return Target{Host: host, Port: uint16(port), Network: network}, nil
}

func (target Target) Address() string {
	return net.JoinHostPort(target.Host, strconv.Itoa(int(target.Port)))
}

func normalize(host string) string { return strings.TrimSuffix(strings.ToLower(host), ".") }

func (r Resource) Matches(target Target) bool {
	if (r.Protocol != "all" && r.Protocol != target.Network) || target.Port < r.FirstPort || target.Port > r.LastPort {
		return false
	}
	ip, err := netip.ParseAddr(target.Host)
	if r.Domain != "" {
		if err == nil {
			return false
		}
		domain := normalize(r.Domain)
		if domain == "*" {
			return true
		}
		if suffix, wildcard := strings.CutPrefix(domain, "*."); wildcard {
			return suffix != "" && strings.HasSuffix(target.Host, "."+suffix)
		}
		return domain == target.Host
	}
	if err != nil || !r.First.IsValid() || !r.Last.IsValid() {
		return false
	}
	ip, first, last := ip.Unmap(), r.First.Unmap(), r.Last.Unmap()
	return first.BitLen() == ip.BitLen() && last.BitLen() == ip.BitLen() && first.Compare(ip) <= 0 && last.Compare(ip) >= 0
}

type Profile struct {
	ID        string
	Online    bool
	Resources []Resource
	Disabled  map[string]bool
}

type Snapshot struct {
	profiles []Profile
	choices  map[Target]string
}

type Conflict struct {
	Target     Target
	Candidates []string
}

func (*Conflict) Error() string { return "目标匹配多个接入点，请选择归属" }

func NewSnapshot(profiles []Profile, choices map[Target]string) *Snapshot {
	profiles = slices.Clone(profiles)
	for i := range profiles {
		profiles[i].Resources = slices.Clone(profiles[i].Resources)
		profiles[i].Disabled = maps.Clone(profiles[i].Disabled)
	}
	return &Snapshot{profiles: profiles, choices: maps.Clone(choices)}
}

func (s *Snapshot) Select(target Target) (string, error) {
	var online []string
	var offline, disabled bool
	var chosenDisabled bool
	choice := s.choices[target]
	for _, profile := range s.profiles {
		for _, resource := range profile.Resources {
			if !resource.Matches(target) {
				continue
			}
			if profile.Disabled[resource.AppID] {
				disabled = true
				chosenDisabled = chosenDisabled || profile.ID == choice
				continue
			}
			if profile.ID == choice {
				if profile.Online {
					return choice, nil
				}
				return "", ErrOffline
			}
			if profile.Online {
				online = append(online, profile.ID)
			} else {
				offline = true
			}
			break
		}
	}
	if choice != "" {
		if chosenDisabled {
			return "", ErrDisabled
		}
		return "", ErrOffline
	}
	switch len(online) {
	case 0:
		if offline {
			return "", ErrOffline
		}
		if disabled {
			return "", ErrDisabled
		}
		return "", ErrUnmatched
	case 1:
		return online[0], nil
	default:
		return "", &Conflict{Target: target, Candidates: online}
	}
}
