package settings

const GeoID = "settings.geoMaintenance"

func geoMaintenanceRow(o Options) settingsRow {
	s := o.Snapshot.Service
	key := "geo.action.prepare"
	if s.Active {
		key = "geo.action.update"
	}
	if o.GeoBusy {
		key = "geo.action.cancelPreparation"
		if s.Active {
			key = "geo.action.stopWaiting"
		}
	}
	available := s.State == "active" && s.Active || !s.Active && s.PID == 0 && (s.State == "inactive" || s.State == "failed")
	return settingsRow{label: o.Locale.T(key), control: settingsLink, actions: []action{{
		id: GeoID, label: settingsDetailChevron, enabled: o.Snapshot.Installed && (o.GeoBusy || !o.Busy && available),
	}}}
}
