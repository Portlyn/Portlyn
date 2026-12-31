package domain

import "time"

// ContainerPort is a port of a container and the address that leads to it.
type ContainerPort struct {
	Protocol      string `json:"protocol" validate:"oneof=tcp udp"`
	Host          string `json:"host" validate:"required,max=255"`
	Port          int    `json:"port" validate:"min=1,max=65535"`
	ContainerPort int    `json:"container_port" validate:"min=1,max=65535"`
}

type Container struct {
	Name  string `json:"name" validate:"required,max=255"`
	Image string `json:"image" validate:"max=512"`
	// Labels has the portlyn.* labels without that prefix.
	Labels map[string]string `json:"labels,omitempty" validate:"max=20"`
	Ports  []ContainerPort   `json:"ports" validate:"max=50,dive"`
}

type ContainerReport struct {
	Containers []Container `json:"containers" validate:"max=300"`
	Error      string      `json:"error,omitempty" validate:"max=255"`
}

// ContainerHost is what admins decided about the containers of one server.
type ContainerHost struct {
	ID uint `gorm:"primaryKey"`
	// NodeID is 0 for the hub itself.
	NodeID        uint            `gorm:"uniqueIndex;not null"`
	LabelsAllowed bool            `gorm:"not null"`
	Hidden        JSONStringSlice `gorm:"type:text;not null"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ServiceContainer ties a service to the container it leads to.
type ServiceContainer struct {
	ID        uint   `gorm:"primaryKey"`
	ServiceID uint   `gorm:"uniqueIndex;not null"`
	NodeID    uint   `gorm:"index;not null"`
	Name      string `gorm:"size:255;not null"`
	Port      int    `gorm:"not null"`
	// TargetURL is the last known one. Another target in the service means that
	// somebody changed it by hand.
	TargetURL string `gorm:"size:512;not null"`
	ByLabel   bool   `gorm:"not null"`
	// Fixed names what else the labels decide besides address and target.
	Fixed JSONStringSlice `gorm:"type:text;not null"`
	// Paused is set when the service was paused because of its container.
	Paused    bool      `gorm:"not null"`
	Problem   string    `gorm:"size:255;not null"`
	SeenAt    time.Time `gorm:"not null"`
	CreatedAt time.Time
	UpdatedAt time.Time
}
