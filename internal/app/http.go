package app

import (
	"context"
	"errors"
	"net"
	"net/netip"

	"mingin/internal/routing"
)

// DialHTTPContext applies the tunnel policy first. Only traffic with no known
// gateway route may use the normal network.
func (s *Service) DialHTTPContext(ctx context.Context, network, address string) (net.Conn, error) {
	conn, err := s.DialContext(ctx, network, address)
	if !errors.Is(err, routing.ErrUnmatched) {
		return conn, err
	}
	target, err := routing.ParseTarget(network, address)
	if err != nil {
		return nil, err
	}
	var direct net.Dialer
	if _, err := netip.ParseAddr(target.Host); err == nil {
		return direct.DialContext(ctx, network, target.Address())
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", target.Host)
	if err != nil {
		return nil, err
	}
	var unmatched []string
	for _, ip := range addresses {
		literal := target
		literal.Host = ip.Unmap().String()
		conn, err := s.DialContext(ctx, network, literal.Address())
		if !errors.Is(err, routing.ErrUnmatched) {
			return conn, err
		}
		unmatched = append(unmatched, literal.Address())
	}
	var dialError error
	for _, address := range unmatched {
		conn, dialError = direct.DialContext(ctx, network, address)
		if dialError == nil {
			return conn, nil
		}
	}
	if dialError == nil {
		dialError = routing.ErrUnmatched
	}
	return nil, dialError
}
