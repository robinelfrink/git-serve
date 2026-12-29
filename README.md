# Git-Serve

Serve websites sourced from a git repository.

## Features

*  Serves files, nothing else.
*  Clones the repository into a memory filesystem.
*  Supports https token authentication.
*  If a request points at a folder, the file `index.html` in that folder is
   served, if found.
*  Pulls the repository at a regular interval.
*  Refuses paths defined in `.ignore` if it exists. Paths `.git` and `.ignore`
   _always_ result in 404.

## Usage

```
Usage of git-serve:
  -interval duration
        Interval at which to pull the git repository (default 5m0s)
  -path string
        Path within the repository to host from (GIT_SERVE_REF) (default "/")
  -port int
        Port on which to listen for HTTP requests (GIT_SERVE_LISTEN) (default 8080)
  -ref string
        Git reference to host from (GIT_SERVE_REF) (default "main")
  -token string
        Access token for private HTTPS repository (GIT_SERVE_TOKEN)
  -url string
        Git repository URL to host (GIT_SERVE_URL)
  -verbose
        Enable verbose logging (GIT_SERVE_VERBOSE)
  -version
        Show go-serve version
```
