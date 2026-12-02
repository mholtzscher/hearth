package accuweather

import (
	"context"
	"errors"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

var errRegistrationMismatch = errors.New("allergy registration mapping mismatch")

func (a *Adapter) register(ctx context.Context) (map[string]string, error) {
	externalID := "location"
	registration := adapter.Registration{
		BindingKey: externalID,
		Device: adapter.DeviceDescriptor{
			ExternalID: &externalID,
			Name:       a.client.config.LocationName,
			Kind:       "sensor",
		},
	}
	for _, i := range a.items {
		descriptors, err := i.descriptors()
		if err != nil {
			return nil, err
		}
		registration.Entities = append(registration.Entities, descriptors...)
	}
	outlook, err := outlookDescriptor(a.items)
	if err != nil {
		return nil, err
	}
	registration.Entities = append(registration.Entities, outlook)
	binding, err := a.session.Register(ctx, registration)
	if err != nil {
		return nil, err
	}
	if binding.BindingKey != externalID || len(binding.Entities) != len(registration.Entities) {
		return nil, errRegistrationMismatch
	}
	ids := make(map[string]string, len(binding.Entities))
	for _, entity := range binding.Entities {
		if ids[entity.Key] != "" || entity.EntityID == "" {
			return nil, errRegistrationMismatch
		}
		ids[entity.Key] = entity.EntityID
	}
	for _, descriptor := range registration.Entities {
		if ids[descriptor.Key] == "" {
			return nil, errRegistrationMismatch
		}
	}
	return ids, nil
}
