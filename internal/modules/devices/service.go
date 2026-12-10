package devices

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/mholtzscher/hearth/internal/process/lifecycle"
)

type Dependencies struct {
	Logger *slog.Logger
	Now    func() time.Time
	// ObservationRetention is the non-current observation retention window
	// PruneHistory applies. It must be at least MinimumObservationRetention;
	// zero is unconfigured and fails safely at prune time, never at
	// construction.
	ObservationRetention time.Duration
	DeviceFacts          DeviceFactNotifier
	NewDeviceID          func() (DeviceID, error)
	NewEntityID          func() (EntityID, error)
	NewCommandID         func() (CommandID, error)
	NewCorrelationID     func() (CorrelationID, error)
	NewLabelID           func() (LabelID, error)
	// ArtworkTransport fetches media player artwork; nil uses http.DefaultTransport.
	ArtworkTransport http.RoundTripper
}

// Stores groups persistence capabilities consumed by Service.
type Stores struct {
	Registration         RegistrationRepository
	OwnedMappings        OwnedMappingRepository
	AdapterReads         AdapterReader
	AvailabilityHistory  AvailabilityHistoryRepository
	HealthProjection     HealthProjectionRepository
	Availability         AvailabilityRepository
	Reads                ReadRepository
	HistoryRollups       HistoryRollupReader
	StateChanges         StateChangeReader
	FieldMinuteExtremes  FieldMinuteExtremesReader
	AvailabilityTimeline AvailabilityTimelineReader
	Enablement           EnablementRepository
	Metadata             MetadataRepository
	Labels               LabelRepository
	Commands             CommandLedger
	Observations         ObservationRepository
	EntityEvents         EntityEventRepository
}

type Service struct {
	logger           *slog.Logger
	stores           Stores
	sender           CommandSender
	catalog          *TypeCatalog
	dependencies     Dependencies
	deviceFacts      DeviceFactNotifier
	waiters          commandWaiters
	commandAdmission *lifecycle.AdmissionGroup
	artwork          *http.Client
}

type commandWaiters struct {
	mutex sync.Mutex
	byID  map[CommandID]chan CommandResult
}

func NewService(stores Stores, sender CommandSender, catalog *TypeCatalog, dependencies Dependencies) *Service {
	logger := dependencies.Logger
	if logger == nil {
		logger = slog.Default().With(slog.String("component", "devices"))
	}
	if dependencies.Now == nil {
		dependencies.Now = time.Now
	}
	if dependencies.NewDeviceID == nil {
		dependencies.NewDeviceID = NewDeviceID
	}
	if dependencies.NewEntityID == nil {
		dependencies.NewEntityID = NewEntityID
	}
	if dependencies.NewCommandID == nil {
		dependencies.NewCommandID = NewCommandID
	}
	if dependencies.NewCorrelationID == nil {
		dependencies.NewCorrelationID = NewCorrelationID
	}
	if dependencies.NewLabelID == nil {
		dependencies.NewLabelID = NewLabelID
	}
	return &Service{
		artwork:          newArtworkClient(dependencies.ArtworkTransport),
		logger:           logger,
		stores:           stores,
		sender:           sender,
		catalog:          catalog,
		dependencies:     dependencies,
		deviceFacts:      dependencies.DeviceFacts,
		waiters:          commandWaiters{byID: make(map[CommandID]chan CommandResult)},
		commandAdmission: lifecycle.NewAdmissionGroup(),
	}
}

// StopAdmission rejects new Commands with ErrCommandUnavailable.
// It is idempotent and does not wait for admitted Commands.
func (service *Service) StopAdmission() {
	service.commandAdmission.CloseAdmission()
}

// CommandAdmissionOpen reports whether new Commands are allowed.
func (service *Service) CommandAdmissionOpen() bool {
	return service.commandAdmission.AdmissionOpen()
}

// Drain closes admission and joins admitted Commands without canceling them.
// A context error stops waiting, not the Commands; admission stays closed.
// Keep shared dependencies alive until a drain succeeds.
func (service *Service) Drain(ctx context.Context) error {
	service.StopAdmission()
	return service.commandAdmission.Wait(ctx)
}
