package http

import (
	"context"

	"portlyn/internal/domain"
)

type containerWish struct {
	labelledService
	err   error
	moves bool
}

// readWishes notes which hosts the containers ask for before any of them gets
// one. Two that swap their hosts would otherwise wait for each other for ever.
func (c *containerSync) readWishes(domains []domain.Domain) {
	c.wishes = map[string]*containerWish{}
	for name, container := range c.wanting {
		wish, err := c.wishOf(container, domains)
		c.wishes[name] = &containerWish{labelledService: wish, err: err, moves: err == nil}
	}
	// Whoever cannot move stays where it is, and so does everybody waiting for it.
	for again := true; again; {
		again = false
		for name, wish := range c.wishes {
			link := c.labelled[name]
			if link == nil || !wish.moves {
				continue
			}
			if holder := c.holderOf(wish.host, c.service(link.ServiceID)); holder != nil && !c.leaves(holder.ID, wish.host) {
				wish.moves = false
				again = true
			}
		}
	}
}

func (c *containerSync) wishOf(container domain.Container, domains []domain.Domain) (labelledService, error) {
	wish, err := readContainerLabels(container, domains, normalizeBridgeHost(c.s.cfg.FrontendBaseURL))
	if link := c.labelled[container.Name]; err == nil && (link == nil || link.TargetURL != wish.targetURL) {
		err = validateServiceTargetURL(wish.targetURL)
	}
	return wish, err
}

// leaves tells whether the container of a service asks for another host now and
// will get it.
func (c *containerSync) leaves(serviceID uint, host string) bool {
	for name, link := range c.labelled {
		if wish := c.wishes[name]; wish != nil && link.ServiceID == serviceID {
			return wish.moves && wish.host != host
		}
	}
	return false
}

// labelAll goes by name. A host that somebody is about to leave can already be
// given away, for a moment both services have it.
func (c *containerSync) labelAll(ctx context.Context, names []string, domains []domain.Domain) {
	c.readWishes(domains)
	for _, name := range names {
		if err := c.label(ctx, c.wanting[name]); err != nil {
			c.failed(name, err)
		}
	}
}
