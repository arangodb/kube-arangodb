//
// DISCLAIMER
//
// Copyright 2024-2026 ArangoDB GmbH, Cologne, Germany
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// Copyright holder is ArangoDB GmbH, Cologne, Germany
//

package svc

import (
	"context"
	"fmt"
	"io/fs"
	"net"
	goHttp "net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
	"github.com/arangodb/kube-arangodb/pkg/util/shutdown"
)

type ServiceStarter interface {
	Wait() error

	Address() string
	Unix() string

	HTTPAddress() string
	HTTPExternalAddress() string
	HTTPUnix() string
}

type serviceStarter struct {
	service *service

	address, httpAddress, httpExternalAddress, unix, httpUnix string

	error error
	done  chan struct{}
}

func (s *serviceStarter) HTTPUnix() string {
	return s.httpUnix
}

func (s *serviceStarter) Address() string {
	return s.address
}

func (s *serviceStarter) Unix() string {
	return s.unix
}

func (s *serviceStarter) HTTPAddress() string {
	return s.httpAddress
}

func (s *serviceStarter) HTTPExternalAddress() string {
	return s.httpExternalAddress
}

func (s *serviceStarter) Wait() error {
	<-s.done

	return s.error
}

func (s *serviceStarter) run(ctx context.Context, health Health, grpcListener, unixGRPCListener, httpListener, externalHTTPListener, unixHTTPListener net.Listener, conn *grpc.ClientConn) {
	defer close(s.done)

	s.error = s.runE(ctx, health, grpcListener, unixGRPCListener, httpListener, externalHTTPListener, unixHTTPListener, conn)
}

func (s *serviceStarter) runE(ctx context.Context, health Health, grpcListener, unixGRPCListener, httpListener, externalHTTPListener, unixHTTPListener net.Listener, conn *grpc.ClientConn) error {
	ctx, c := context.WithCancel(ctx)
	defer c()

	defer func() {
		if err := conn.Close(); err != nil {
			logger.Err(err).Warn("Failed to close connection")
		}
	}()

	var serveError error

	wg, nctx := errgroup.WithContext(ctx)

	wg.Go(func() error {
		go func() {
			<-nctx.Done()

			s.service.grpc.network.GracefulStop()
		}()

		if err := s.service.grpc.network.Serve(grpcListener); !errors.AnyOf(err, grpc.ErrServerStopped) {
			return err
		}

		return nil
	})

	wg.Go(func() error {
		if s.service.cfg.Unix == "" {
			return nil
		}

		go func() {
			<-nctx.Done()

			s.service.grpc.unix.GracefulStop()
		}()

		if err := s.service.grpc.unix.Serve(unixGRPCListener); !errors.AnyOf(err, grpc.ErrServerStopped) {
			return err
		}

		return nil
	})

	wg.Go(func() error {
		if s.service.cfg.Gateway == nil || s.service.cfg.Gateway.Address == "" {
			return nil
		}

		go func() {
			<-nctx.Done()

			s.service.http.network.Close()
		}()

		// Serve the HTTP gateway over TLS only when the HTTP server has a TLS configuration. This is
		// decoupled from the gRPC TLS flag so an Insecure gateway can stay plain while gRPC keeps TLS.
		if s.service.http.network.TLSConfig != nil {
			if err := s.service.http.network.ServeTLS(httpListener, "", ""); !errors.AnyOf(err, goHttp.ErrServerClosed) {
				return err
			}
		} else {
			if err := s.service.http.network.Serve(httpListener); !errors.AnyOf(err, goHttp.ErrServerClosed) {
				return err
			}
		}

		return nil
	})

	wg.Go(func() error {
		if s.service.cfg.Gateway == nil || s.service.cfg.Gateway.ExternalAddress == "" {
			return nil
		}

		go func() {
			<-nctx.Done()

			s.service.http.external.Close()
		}()

		// The external listener follows the service TLS options: TLS on a secure deployment, plain
		// otherwise. It is never served plain while the service has TLS.
		if s.service.http.external.TLSConfig != nil {
			if err := s.service.http.external.ServeTLS(externalHTTPListener, "", ""); !errors.AnyOf(err, goHttp.ErrServerClosed) {
				return err
			}
		} else {
			if err := s.service.http.external.Serve(externalHTTPListener); !errors.AnyOf(err, goHttp.ErrServerClosed) {
				return err
			}
		}

		return nil
	})

	wg.Go(func() error {
		if s.service.cfg.Gateway == nil || s.service.cfg.Gateway.Unix == "" {
			return nil
		}

		go func() {
			<-nctx.Done()

			s.service.http.unix.Close()
		}()

		if err := s.service.http.unix.Serve(unixHTTPListener); !errors.AnyOf(err, goHttp.ErrServerClosed) {
			return err
		}

		return nil
	})

	done := make(chan struct{})

	go func() {
		defer close(done)

		serveError = wg.Wait()
	}()

	for _, h := range s.service.handlers {
		health.Update(h.Name(), h.Health(ctx))
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			return serveError
		case <-ticker.C:
			for _, h := range s.service.handlers {
				health.Update(h.Name(), h.Health(ctx))
			}
		}
	}
}

func newServiceStarter(ctx context.Context, service *service, health Health) ServiceStarter {
	st := &serviceStarter{
		service: service,
		error:   nil,
		done:    make(chan struct{}),
	}

	logger.Str("address", service.cfg.Address).Info("Starting GRPC Listener")

	ln, err := net.Listen("tcp", service.cfg.Address)
	if err != nil {
		return serviceError{err}
	}

	pr := ln.Addr().(*net.TCPAddr)
	if pr.IP.IsUnspecified() {
		st.address = fmt.Sprintf("127.0.0.1:%d", pr.Port)
	} else {
		st.address = fmt.Sprintf("%s:%d", pr.IP.String(), pr.Port)
	}

	fipsLogger.SystemAccess().Str("address", st.address).Bool("tls", service.tls).Info("Service listener started")
	logger.Str("address", st.address).Info("Started GRPC Listener")

	var gsln, hln, hxln, hsln net.Listener

	if unix := service.cfg.Unix; unix != "" {
		if err := os.MkdirAll(filepath.Dir(unix), 0755); err != nil {
			return serviceError{err}
		}

		if err := os.Remove(unix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return serviceError{err}
		}

		logger.Str("address", unix).Info("Starting GRPC UNIX Listener")
		ln, err := net.Listen("unix", service.cfg.Unix)
		if err != nil {
			return serviceError{err}
		}

		if err := os.Chmod(unix, 0777); err != nil {
			return serviceError{err}
		}

		st.unix = unix

		gsln = ln
		logger.Str("address", unix).Info("Started GRPC UNIX Listener")
	} else {
		logger.Info("Starting GRPC UNIX Listener skipped")
	}

	conn, err := service.dial(st.address, st.unix)
	if err != nil {
		return serviceError{err}
	}

	if gateway := service.cfg.Gateway; gateway != nil && gateway.Address != "" {
		logger.Str("address", service.cfg.Gateway.Address).Info("Starting HTTP Listener")

		mux := gateway.newServeMux()

		for _, handler := range service.handlers {
			if h, ok := handler.(HandlerGateway); ok {
				if err := h.Gateway(shutdown.Context(), mux, conn); err != nil {
					return serviceError{err}
				}
			}
		}

		service.http.network.Handler = service.cfg.Wrap.Wrap(mux)

		httpln, err := net.Listen("tcp", service.cfg.Gateway.Address)
		if err != nil {
			return serviceError{err}
		}

		pr := httpln.Addr().(*net.TCPAddr)
		if pr.IP.IsUnspecified() {
			st.httpAddress = fmt.Sprintf("127.0.0.1:%d", pr.Port)
		} else {
			st.httpAddress = fmt.Sprintf("%s:%d", pr.IP.String(), pr.Port)
		}

		hln = httpln

		logger.Str("address", st.httpAddress).Info("Started HTTP Listener")
	} else {
		logger.Info("Starting HTTP Listener skipped")
	}

	if gateway := service.cfg.Gateway; gateway != nil && gateway.ExternalAddress != "" {
		logger.Str("address", gateway.ExternalAddress).Info("Starting External HTTP Listener")

		mux := gateway.newServeMux()

		for _, handler := range service.handlers {
			if h, ok := handler.(HandlerGateway); ok {
				if err := h.Gateway(shutdown.Context(), mux, conn); err != nil {
					return serviceError{err}
				}
			}
		}

		service.http.external.Handler = service.cfg.Wrap.Wrap(mux)

		httpxln, err := net.Listen("tcp", gateway.ExternalAddress)
		if err != nil {
			return serviceError{err}
		}

		hxln = httpxln

		pr := httpxln.Addr().(*net.TCPAddr)
		if pr.IP.IsUnspecified() {
			st.httpExternalAddress = fmt.Sprintf("127.0.0.1:%d", pr.Port)
		} else {
			st.httpExternalAddress = fmt.Sprintf("%s:%d", pr.IP.String(), pr.Port)
		}

		logger.Str("address", st.httpExternalAddress).Info("Started External HTTP Listener")
	} else {
		logger.Info("Starting External HTTP Listener skipped")
	}

	if gateway := service.cfg.Gateway; gateway != nil && gateway.Unix != "" {
		if err := os.MkdirAll(filepath.Dir(gateway.Unix), 0755); err != nil {
			return serviceError{err}
		}

		if err := os.Remove(gateway.Unix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return serviceError{err}
		}

		mux := gateway.newServeMux()

		for _, handler := range service.handlers {
			if h, ok := handler.(HandlerGateway); ok {
				if err := h.Gateway(shutdown.Context(), mux, conn); err != nil {
					return serviceError{err}
				}
			}
		}

		service.http.unix.Handler = service.cfg.Wrap.Wrap(mux)

		logger.Str("address", gateway.Unix).Info("Starting UNIX HTTP Listener")
		ln, err := net.Listen("unix", gateway.Unix)
		if err != nil {
			return serviceError{err}
		}

		if err := os.Chmod(gateway.Unix, 0777); err != nil {
			return serviceError{err}
		}

		st.httpUnix = gateway.Unix

		hsln = ln
		logger.Str("address", gateway.Unix).Info("Started UNIX HTTP Listener")
	} else {
		logger.Info("Starting UNIX HTTP Listener skipped")
	}

	go st.run(ctx, health, ln, gsln, hln, hxln, hsln, conn)

	return st
}
