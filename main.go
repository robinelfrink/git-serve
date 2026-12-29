package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/vigo/getenv"

	"github.com/go-git/go-billy/v6"
	"github.com/go-git/go-billy/v6/memfs"
	"github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/client"
	"github.com/go-git/go-git/v6/storage/memory"

	githttp "github.com/go-git/go-git/v6/plumbing/transport/http"

	log "github.com/sirupsen/logrus"

	"github.com/codeglyph/go-dotignore/v2"
)

var (
	Version = "development"

	port = flag.Int("port", 8080,
		"Port on which to listen for HTTP requests (GIT_SERVE_LISTEN)")
	url = flag.String("url", "",
		"Git repository URL to host (GIT_SERVE_URL)")
	token = flag.String("token", "",
		"Access token for private HTTPS repository (GIT_SERVE_TOKEN)")
	ref = flag.String("ref", "main",
		"Git reference to host from (GIT_SERVE_REF)")
	path = flag.String("path", "/",
		"Path within the repository to host from (GIT_SERVE_REF)")
	interval = flag.Duration("interval", time.Minute*5,
		"Interval at which to pull the git repository")
	versionFlag = flag.Bool("version", false,
		"Show go-serve version")
	verboseLogging = flag.Bool("verbose", false,
		"Enable verbose logging (GIT_SERVE_VERBOSE)")
)

type Config struct {
	port  int
	url   string
	token string
	ref   string
	path  string
}

type Server struct {
	mutex   sync.RWMutex
	fs      billy.Filesystem
	repo    *git.Repository
	cfg     Config
	ignore  []string
	matcher *dotignore.PatternMatcher
}

func NewServer(cfg Config) (*Server, error) {
	s := &Server{cfg: cfg}

	var err error

	opts := []client.Option{}

	if cfg.token != "" {
		opts = append(opts, client.WithHTTPAuth(&githttp.TokenAuth{
			Token: cfg.token,
		}))
	}

	s.fs = memfs.New()
	s.repo, err = git.Clone(memory.NewStorage(), s.fs, &git.CloneOptions{
		URL:           s.cfg.url,
		ReferenceName: plumbing.ReferenceName(s.cfg.ref),
		Depth:         1,
		ClientOptions: opts,
	})

	if err != nil {
		return nil, err
	}

	err = s.UpdateIgnoreList()
	if err != nil {
		return nil, err
	}

	return s, nil
}

func (s *Server) UpdateIgnoreList() error {
	tree, err := s.repo.Worktree()
	if err != nil {
		return err
	}

	var ignore = filepath.Join(tree.Filesystem().Root(), s.cfg.path, ".ignore")
	lines := []string{".git", ".ignore"}

	log.Debugf("Trying to read %s", ignore)
	_, err = os.Stat(ignore)
	if errors.Is(err, os.ErrNotExist) {
		s.ignore = lines
	} else if err != nil {
		return err
	} else {
		file, err := os.Open(ignore)
		if err != nil {
			return err
		}
		defer func() {
			_ = file.Close()
		}()

		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := scanner.Text()
			log.Debugf("    %s", line)
			lines = append(lines, line)
		}
		if err = scanner.Err(); err != nil {
			return err
		}

		s.ignore = lines
	}

	s.matcher, err = dotignore.NewPatternMatcher(s.ignore)
	return err
}

func (s *Server) Pull() error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	tree, err := s.repo.Worktree()
	if err != nil {
		return err
	}
	log.Debug("Pull repository")

	err = tree.Pull(&git.PullOptions{
		RemoteName: "origin",
		Force:      true,
	})
	if errors.Is(err, git.NoErrAlreadyUpToDate) {
		return nil
	} else if err != nil {
		return err
	}

	err = s.UpdateIgnoreList()
	return err
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mutex.RLock()
	defer s.mutex.RUnlock()

	path := filepath.Clean(r.URL.Path)

	match, err := s.matcher.Matches(path)
	if err != nil {
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		log.Error(err)
		return
	} else if match {
		http.NotFound(w, r)
		log.Debugf("Ignoring %s", path)
		return
	}

	realPath := filepath.Join(s.cfg.path, path)
	info, err := s.fs.Stat(realPath)
	if err != nil {
		http.NotFound(w, r)
		log.Debugf("%s: %s", err, realPath)
		return
	} else if info.IsDir() {
		realPath = filepath.Join(realPath, "index.html")
	}

	file, err := s.fs.Open(realPath)
	if err != nil {
		http.NotFound(w, r)
		log.Infof("Not found %s", realPath)
		return
	}
	defer func() {
		_ = file.Close()
	}()

	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
	log.Infof("Serving %s", realPath)
}

func main() {
	flag.Parse()

	log.SetFormatter(&log.TextFormatter{
		FullTimestamp: true,
	})

	if *getenv.Bool("GIT_SERVE_VERBOSE", *verboseLogging) {
		log.SetLevel(log.DebugLevel)
	}

	if *versionFlag {
		log.Info("go-serve ", Version)
		os.Exit(0)
	}

	s, err := NewServer(Config{
		port:  *getenv.Int("GIT_SERVE_LISTEN", *port),
		url:   *getenv.String("GIT_SERVE_URL", *url),
		token: *getenv.String("GIT_SERVE_TOKEN", *token),
		ref:   *getenv.String("GIT_SERVE_REF", *ref),
		path:  *getenv.String("GIT_SERVE_PATH", *path),
	})
	if err != nil {
		log.Fatalf("Startup failed: %v", err)
	}

	go func() {
		ticker := time.NewTicker(*interval)
		defer ticker.Stop()
		for range ticker.C {
			if err := s.Pull(); err != nil {
				log.Printf("Sync error: %v", err)
			}
		}
	}()

	http.HandleFunc("/webhook", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := s.Pull(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Synced"))
	})

	http.Handle("/", s)

	log.Info("Serving site on :", s.cfg.port)
	log.Fatal(http.ListenAndServe(fmt.Sprintf(":%d", s.cfg.port), nil))
}
