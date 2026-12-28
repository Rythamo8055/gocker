package core

import "time"

// Neighbor is a container on the engine of this machine that this panel did not make, such as an app of another panel.
type Neighbor struct {
	ID       string
	Name     string            // without the slash in front
	Image    string            // as it was asked for, e.g. postgres:17
	ImageID  string            // sha256:…
	Labels   map[string]string // never nil
	Running  bool
	Restart  string            // its restart policy: no, always, unless-stopped or on-failure
	Env      map[string]string // everything it runs with
	OwnEnv   map[string]string // the part of Env that does not come from its image
	Command  []string          // the arguments it was given instead of those of its image, nil = none
	Line     []string          // everything it was started with, whoever said it: the image or a person
	Created  time.Time         // the zero time when the engine does not say
	MemoryMB int               // what it may use at most, 0 = no limit
	CPUMilli int               // the same in thousandths of a core
	Mounts   []NeighborMount
	Networks map[string]string // the names of its networks with its address there
	Ports    []NeighborPort    // that are open on this machine
	Service  string            // of Docker Swarm, "" when it is an ordinary container
	AppID    string            // the app of this panel that it belongs to; only MountsOfAll shows such containers
}

// The kinds of a NeighborMount.
const (
	MountVolume = "volume"
	MountBind   = "bind"
)

// NeighborMount is storage of a Neighbor.
type NeighborMount struct {
	Kind     string
	Name     string // of the volume
	Source   string // the folder or file on the machine
	Path     string // in the container
	ReadOnly bool
}

// NeighborPart is storage of a Neighbor on its way into a storage of ours.
type NeighborPart struct {
	From NeighborMount
	Into string // the folder there, or the name of a single file; "" for all of it
}

// NeighborPort is a port of a Neighbor.
type NeighborPort struct {
	HostIP   string
	HostPort int // on this machine; 0 when only other containers reach it
	Port     int
	Protocol string // tcp or udp
}

// NeighborService is a service of Docker Swarm. It has containers only while it has replicas.
type NeighborService struct {
	ID       string
	Name     string
	Labels   map[string]string // its own and those of its containers, never nil
	Image    string
	Replicas int
	Global   bool // one on every machine; it cannot be scaled down
}

// Bystander is what people see of a container that this panel did not make. Nothing of what it runs with is in it,
// because that often holds passwords.
type Bystander struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Image       string   `json:"image"`
	Group       string   `json:"group"` // the compose project or the service of Docker Swarm it belongs to
	State       string   `json:"state"` // running, exited, paused, restarting, created, dead
	Status      string   `json:"status"`
	Ports       []string `json:"ports"` // that are open on the machine, e.g. "8080/tcp" or "127.0.0.1:5432/tcp"
	CPU         float64  `json:"cpu"`   // percent of one core, -1 = not measured
	MemoryBytes uint64   `json:"memoryBytes"`
}
