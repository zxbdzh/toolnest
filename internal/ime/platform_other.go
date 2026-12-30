//go:build !windows

package ime

import (
	"errors"
)

func (s *Service) probe() (bool, bool, bool, bool, string) {
	return false, false, false, false, ""
}
func (s *Service) idle() bool                                   { return false }
func (s *Service) personal(*client, string, string, bool) error { return errors.ErrUnsupported }
func (s *Service) components(*client, string, bool) error       { return errors.ErrUnsupported }
