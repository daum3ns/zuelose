package update

import "context"

// Service combines update checks and installation for front ends.
type Service struct {
	Checker   Checker
	Installer Installer
}

// NewService returns a Service with production defaults.
func NewService() *Service {
	return &Service{}
}

// Check looks for a newer release for current.
func (s *Service) Check(ctx context.Context, current string, bypassCache bool) (Release, error) {
	return s.Checker.Check(ctx, current, bypassCache)
}

// Dismiss records version so it does not prompt again.
func (s *Service) Dismiss(version string) error {
	return s.Checker.Dismiss(version)
}

// Install downloads, verifies, and installs release.
func (s *Service) Install(ctx context.Context, release Release, goos, goarch string, progress func(Progress)) (string, error) {
	installer := s.Installer
	installer.Progress = progress
	return installer.Install(ctx, release, goos, goarch)
}
