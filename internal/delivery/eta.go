package delivery

import "math"

const earthRadiusM = 6371000.0

// HaversineMeters returns great-circle distance in meters between two points.
func HaversineMeters(a, b GeoPoint) float64 {
	lat1 := a.Lat * math.Pi / 180
	lat2 := b.Lat * math.Pi / 180
	dLat := (b.Lat - a.Lat) * math.Pi / 180
	dLng := (b.Lng - a.Lng) * math.Pi / 180

	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * earthRadiusM * math.Asin(math.Min(1, math.Sqrt(h)))
}

// CalculateETASeconds estimates travel time: courier→restaurant + restaurant→customer
// at AverageCourierSpeedKMH. Returns at least 60 seconds when distance is non-zero.
func CalculateETASeconds(courier, pickup, dropoff GeoPoint) int {
	toPickup := HaversineMeters(courier, pickup)
	toDropoff := HaversineMeters(pickup, dropoff)
	totalM := toPickup + toDropoff
	if totalM <= 0 {
		return 0
	}
	speedMS := AverageCourierSpeedKMH * 1000.0 / 3600.0
	secs := int(math.Ceil(totalM / speedMS))
	if secs < 60 {
		return 60
	}
	return secs
}

// WithinZone reports whether point is inside a circle around center with radiusM.
func WithinZone(center, point GeoPoint, radiusM float64) bool {
	if radiusM <= 0 {
		radiusM = DefaultZoneRadiusM
	}
	return HaversineMeters(center, point) <= radiusM
}
