package netmore

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/diwise/iot-agent/internal/pkg/application/types"

	"github.com/matryer/is"
)

func TestUplink(t *testing.T) {
	is := is.New(t)
	var uplinkEvents []UplinkEvent
	err := json.Unmarshal([]byte(up), &uplinkEvents)
	is.NoErr(err)
}

func TestUplinkAll(t *testing.T) {
	is := is.New(t)
	var uplinkEvents []UplinkEvent
	err := json.Unmarshal([]byte(upall), &uplinkEvents)
	is.NoErr(err)
}

func TestHandleUplinkAll(t *testing.T) {
	is := is.New(t)
	ue, err := HandleEvent(context.Background(), "payload", []byte(upall))
	is.NoErr(err)
	is.Equal(ue.DevEUI, "363536305d398e11")
}

func TestHandleUplink(t *testing.T) {
	is := is.New(t)
	ue, err := HandleEvent(context.Background(), "payload", []byte(up))
	is.NoErr(err)
	is.Equal(ue.DevEUI, "70b3d554600002e7")
}

const up string = `[{"devEui":"70b3d554600002e7","sensorType":"cube02","timestamp":"2025-04-10T20:48:22.053Z","payload":"b006b800013008cc98000002b8a8000399000000190840e40000","spreadingFactor":"12","dr":0,"rssi":"-104","snr":"-2","gatewayIdentifier":"824","messageType":"payload","fPort":"2"}]`
const upall string = `[{"devEui":"363536305d398e11","sensorType":"other","timestamp":"2025-04-10T15:22:58.961Z","payload":"809836","freq":867300000,"spreadingFactor":"12","dr":0,"rssi":"-115","snr":"-8.2","gatewayIdentifier":"1789","tags":{"GBG_KOV":[]},"gateways":[{"rssi":"-125","snr":"-17.2","antenna":0,"gatewayIdentifier":"19198","gwEui":"7076ff0056081cc9","mac":"7076ff03a7b0"},{"rssi":"-115","snr":"-8.2","antenna":0,"gatewayIdentifier":"1789","gwEui":"647fdafffe016c40","mac":"647fda016c40"},{"rssi":"-113","snr":"-17","antenna":0,"gatewayIdentifier":"187","gwEui":"00800000a0001f6d","mac":"0008004a35ae"}],"messageType":"payload","fCntUp":4427,"batteryLevel":"0","ack":false,"fPort":"2"}]`

func TestThingParkMQTT(t *testing.T) {
	is := is.New(t)
	event, err := HandleEvent(t.Context(), "70b3d5d7202011da", []byte(`
 {
 "messageType":"payload","sensorType":"other","timestamp":"2026-12-14T12:17:53.920Z",
 "payload":"401d390207","fCntUp":109546,"fPort":"2","dr":4,"spreadingFactor":"8",
 "rssi":"-107","snr":"1","freq":867900000,"devEui":"70b3d5d7202011da",
 "gateways":[{"gwEui":"647fdafffe019aec","rssi":"-110","snr":"0","antenna":0}]
 }`))
	is.NoErr(err)
	is.Equal(event.DevEUI, "70b3d5d7202011da")
	is.Equal(event.SensorType, "other")
	is.Equal(event.Timestamp, time.Date(2026, 12, 14, 12, 17, 53, 920000000, time.UTC))
	is.Equal(event.FCnt, 109546)
	is.Equal(event.Payload, &types.Payload{FPort: 2, Data: []byte{0x40, 0x1d, 0x39, 0x02, 0x07}})
	is.Equal(event.RX, &types.RX{RSSI: -107, LoRaSNR: 1})
	is.Equal(event.TX, &types.TX{Frequency: 867900000, SpreadingFactor: 8, DR: 4})
}

func TestRejectedMessages(t *testing.T) {
	for _, tc := range []struct {
		topic, body string
		want        error
	}{
		{"payload", `{"messageType":"status","devEui":"abcd"}`, types.ErrUnknownMessageType},
		{"status", up, types.ErrUnknownMessageType},
		{"payload", "[]", types.ErrPayloadContainsNoData},
		{"payload", "{}", types.ErrSensorIDMissing},
	} {
		_, err := HandleEvent(t.Context(), tc.topic, []byte(tc.body))
		if err != tc.want {
			t.Errorf("%s: got %v, want %v", tc.body, err, tc.want)
		}
	}
}
