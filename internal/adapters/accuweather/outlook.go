package accuweather

import (
	"context"
	"time"

	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/adapter/dailyoutlookv1"
	contractdailyoutlookv1 "github.com/mholtzscher/hearth/sdk/entitytypes/dailyoutlookv1"
	"github.com/mholtzscher/hearth/sdk/entitytypes/quantitykind"
)

const outlookKey = "allergy-outlook"

// outlookSupport declares one series per catalog item, in catalog order, with
// the same category scale as the item's level Entity. Counted items declare a
// count detail.
func outlookSupport(items []item) dailyoutlookv1.Support {
	series := make(contractdailyoutlookv1.StateSupportSeries, 0, len(items))
	for _, i := range items {
		level := i.levelSupport().State
		bands := make(contractdailyoutlookv1.StateSupportSeriesItemScaleBands, 0, len(*level.Scale.Bands))
		for _, band := range *level.Scale.Bands {
			bands = append(bands, contractdailyoutlookv1.StateSupportSeriesItemScaleBandsItem{
				From: band.From, Words: band.Words, Concern: band.Concern,
			})
		}
		entry := contractdailyoutlookv1.StateSupportSeriesItem{
			Key: i.field, Name: i.name, Unit: level.Unit, QuantityKind: *level.QuantityKind,
			Minimum: level.Minimum, Maximum: level.Maximum,
			Scale: contractdailyoutlookv1.StateSupportSeriesItemScale{Kind: level.Scale.Kind, Bands: &bands},
		}
		if i.counted {
			count := countSupport().State
			entry.Detail = &contractdailyoutlookv1.StateSupportSeriesItemDetail{
				Name: "Count", Unit: count.Unit, QuantityKind: quantitykind.AllergenConcentration,
				Minimum: count.Minimum, Maximum: count.Maximum,
			}
		}
		series = append(series, entry)
	}
	return dailyoutlookv1.Support{State: dailyoutlookv1.StateSupport{Series: series}}
}

func outlookDescriptor(items []item) (adapter.EntityDescriptor, error) {
	return dailyoutlookv1.NewEntityDescriptor(adapter.EntityMetadata{
		Key: outlookKey, ExternalID: "location/" + outlookKey, Name: "Allergy Outlook",
	}, outlookSupport(items))
}

// outlookState holds every decoded day. Each valid level is a value and each
// valid count a detail; an invalid item is absent, never zero. A day with no
// valid item stays, with empty values, so the outlook does not skip a forecast day.
func outlookState(items []item, forecast AllergyForecast) dailyoutlookv1.State {
	periods := make(contractdailyoutlookv1.StatePeriods, 0, len(forecast.Days))
	for _, day := range forecast.Days {
		period := contractdailyoutlookv1.StatePeriodsItem{
			Date: day.Date, Values: contractdailyoutlookv1.StatePeriodsItemValues{},
		}
		details := contractdailyoutlookv1.StatePeriodsItemDetails{}
		for _, i := range items {
			level, present := day.Levels[i.field]
			if !present {
				continue
			}
			period.Values[i.field] = float64(level.Level)
			if i.counted && level.Count != nil {
				details[i.field] = float64(*level.Count)
			}
		}
		if len(details) > 0 {
			period.Details = &details
		}
		periods = append(periods, period)
	}
	return dailyoutlookv1.State{Periods: periods}
}

// publishOutlook publishes every decoded day as one outlook Observation and
// reports the outlook available. A successful poll always has a day with a
// level, because decodeForecast rejects a forecast without one.
func (a *Adapter) publishOutlook(
	ctx context.Context,
	ids map[string]string,
	forecast AllergyForecast,
	received time.Time,
) (adapter.EntityAvailabilityReport, error) {
	observation, err := dailyoutlookv1.NewObservation(dailyoutlookv1.ObservationInput{
		EntityID: ids[outlookKey], Support: outlookSupport(a.items),
		State: outlookState(a.items, forecast), AdapterReceivedAt: received,
	})
	if err != nil {
		return adapter.EntityAvailabilityReport{}, err
	}
	if _, err = a.session.PublishObservation(ctx, observation); err != nil {
		return adapter.EntityAvailabilityReport{}, err
	}
	return adapter.EntityAvailabilityReport{
		EntityID: ids[outlookKey], SourceObservedAt: received, Status: adapter.AvailabilityAvailable,
	}, nil
}
