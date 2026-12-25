package main

import (
	"scarp/internal/ci"
	"scarp/internal/git"
	"scarp/internal/mcpserver"
	"scarp/internal/workspace"
)

// mcpDeps is what AI clients may read through the MCP server: the open projects and their CI.
func mcpDeps(ws *workspace.Service, g *git.Service, c *ci.Service) mcpserver.Deps {
	return mcpserver.Deps{
		Open: func() ([]string, string) {
			snap := ws.GetWorkspaces()
			roots := make([]string, 0, len(snap.Workspaces))
			for _, w := range snap.Workspaces {
				roots = append(roots, w.Root)
			}
			return roots, snap.ActiveRoot
		},
		Repos: func(root string) []string {
			found, err := g.FindRepositories(root)
			if err != nil {
				return nil
			}
			chosen := ""
			if cfg, err := ws.GetSettings(); err == nil {
				chosen = cfg.GitActiveRepo[root]
			}
			repos := make([]string, 0, len(found))
			for _, r := range found {
				if r.Root == chosen {
					repos = append([]string{r.Root}, repos...)
				} else {
					repos = append(repos, r.Root)
				}
			}
			return repos
		},
		CI: c,
	}
}
