package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/diwise/iot-agent/internal/pkg/application"
	"github.com/diwise/iot-agent/internal/pkg/infrastructure/services/mqtt"
	"github.com/diwise/iot-agent/internal/pkg/infrastructure/services/storage"
	"github.com/diwise/iot-agent/pkg/lwm2m"
	"github.com/diwise/iot-device-mgmt/pkg/client"
	dmctest "github.com/diwise/iot-device-mgmt/pkg/test"
	"github.com/diwise/messaging-golang/pkg/messaging"

	"github.com/matryer/is"

	"github.com/diwise/iot-agent/internal/pkg/application/facades"
	"github.com/diwise/iot-agent/internal/pkg/application/types"
	"github.com/diwise/senml"
)

/*
func TestHealthEndpointReturns204StatusNoContent(t *testing.T) {
	is, _, mux := testSetup(t)

	server := httptest.NewServer(mux)
	defer server.Close()

	resp, _ := testRequest(is, http.MethodGet, server.URL+"/health", nil)
	is.Equal(resp.StatusCode, http.StatusNoContent)
}
*/

func TestThatApiCallsMessageReceivedProperlyOnValidMessageFromMQTT(t *testing.T) {
	is, app, mux := testSetup(t)

	server := httptest.NewServer(mux)
	defer server.Close()

	im := types.IncomingMessage{
		ID:     "123",
		Type:   "up",
		Source: "/topic/456/up",
		Data:   []byte(msgfromMQTT),
	}

	b, _ := json.Marshal(im)

	resp, _ := testRequest(is, http.MethodPost, server.URL+"/api/v0/messages", bytes.NewBuffer(b))
	is.Equal(resp.StatusCode, http.StatusCreated)
	is.Equal(len(app.HandleSensorEventCalls()), 1)
}

func TestIncomingMessageStatusCodeMatchesHandleSensorEventErrors(t *testing.T) {
	tests := []struct {
		name       string
		appErr     error
		statusCode int
	}{
		{
			name:       "no device maps to 404",
			appErr:     types.ErrNoDevice,
			statusCode: http.StatusNotFound,
		},
		{
			name:       "decoder error maps to 422",
			appErr:     types.ErrInvalidFPort,
			statusCode: http.StatusUnprocessableEntity,
		},
		{
			name:       "unknown error maps to 500",
			appErr:     errors.New("boom"),
			statusCode: http.StatusInternalServerError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			is := is.New(t)

			app := &application.AppMock{
				HandleSensorEventFunc:           func(ctx context.Context, se types.Event) error { return tc.appErr },
				HandleSensorMeasurementListFunc: func(ctx context.Context, deviceID string, pack senml.Pack) error { return nil },
			}

			mux := http.NewServeMux()
			RegisterHandlers(context.Background(), mux, app, facades.New("servanet"))

			server := httptest.NewServer(mux)
			defer server.Close()

			im := types.IncomingMessage{
				ID:     "123",
				Type:   "up",
				Source: "/topic/456/up",
				Data:   []byte(msgfromMQTT),
			}

			b, _ := json.Marshal(im)

			resp, _ := testRequest(is, http.MethodPost, server.URL+"/api/v0/messages", bytes.NewBuffer(b))
			is.Equal(resp.StatusCode, tc.statusCode)
		})
	}
}

func TestIncomingMessageStatusCodeMatchesFacadeErrors(t *testing.T) {
	tests := []struct {
		name       string
		facadeErr  error
		statusCode int
	}{
		{
			name:       "unknown message type maps to 422",
			facadeErr:  types.ErrUnknownMessageType,
			statusCode: http.StatusUnprocessableEntity,
		},
		{
			name:       "missing sensor id maps to 422",
			facadeErr:  types.ErrSensorIDMissing,
			statusCode: http.StatusUnprocessableEntity,
		},
		{
			name:       "decoder error maps to 422",
			facadeErr:  types.ErrPayloadContainsNoData,
			statusCode: http.StatusUnprocessableEntity,
		},
		{
			name:       "bad payload encoding maps to 422",
			facadeErr:  base64.CorruptInputError(0),
			statusCode: http.StatusUnprocessableEntity,
		},
		{
			name:       "malformed facade payload maps to 422",
			facadeErr:  &json.SyntaxError{Offset: 1},
			statusCode: http.StatusUnprocessableEntity,
		},
		{
			name:       "unimplemented facade maps to 500",
			facadeErr:  errors.New("not implemented"),
			statusCode: http.StatusInternalServerError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			is := is.New(t)

			app := &application.AppMock{
				HandleSensorEventFunc:           func(ctx context.Context, se types.Event) error { return nil },
				HandleSensorMeasurementListFunc: func(ctx context.Context, deviceID string, pack senml.Pack) error { return nil },
			}

			mux := http.NewServeMux()
			RegisterHandlers(context.Background(), mux, app, func(ctx context.Context, messageType string, b []byte) (types.Event, error) {
				return types.Event{}, tc.facadeErr
			})

			server := httptest.NewServer(mux)
			defer server.Close()

			im := types.IncomingMessage{
				ID:     "123",
				Type:   "up",
				Source: "/topic/456/up",
				Data:   []byte(msgfromMQTT),
			}

			b, _ := json.Marshal(im)

			resp, _ := testRequest(is, http.MethodPost, server.URL+"/api/v0/messages", bytes.NewBuffer(b))
			is.Equal(resp.StatusCode, tc.statusCode)
		})
	}
}

func TestSenMLPayload(t *testing.T) {
	is, app, mux := testSetup(t)

	server := httptest.NewServer(mux)
	defer server.Close()

	resp, _ := testRequest(is, http.MethodPost, server.URL+"/api/v0/messages/lwm2m", bytes.NewBuffer([]byte(senMLPayload)))
	is.Equal(resp.StatusCode, http.StatusCreated)
	is.Equal(len(app.HandleSensorMeasurementListCalls()), 1)
}

type fakeMQTTMessage struct {
	topic   string
	payload []byte
	qos     byte
	acked   atomic.Int32
}

func (m *fakeMQTTMessage) Duplicate() bool   { return false }
func (m *fakeMQTTMessage) Qos() byte         { return m.qos }
func (m *fakeMQTTMessage) Retained() bool    { return false }
func (m *fakeMQTTMessage) Topic() string     { return m.topic }
func (m *fakeMQTTMessage) MessageID() uint16 { return 1 }
func (m *fakeMQTTMessage) Payload() []byte   { return m.payload }
func (m *fakeMQTTMessage) Ack()              { m.acked.Add(1) }

func TestQalcosonicUnsupportedFrameVersionReturns422AndIsAckedByMQTTForwarder(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	dmc := &dmctest.DeviceManagementClientMock{
		FindDeviceFromDevEUIFunc: func(ctx context.Context, devEUI string) (client.Device, error) {
			return &dmctest.DeviceMock{
				IDFunc:         func() string { return "qalcosonic-device-id" },
				SensorTypeFunc: func() string { return "qalcosonic" },
				TypesFunc:      func() []string { return []string{"urn:oma:lwm2m:ext:3424"} },
				IsActiveFunc:   func() bool { return true },
				TenantFunc:     func() string { return "default" },
			}, nil
		},
	}

	msgCtx := &messaging.MsgContextMock{
		PublishOnTopicFunc: func(ctx context.Context, message messaging.TopicMessage) error { return nil },
		SendCommandToFunc:  func(ctx context.Context, command messaging.Command, key string) error { return nil },
	}

	store := &storage.StorageMock{
		SaveFunc: func(ctx context.Context, se types.Event, device client.Device, payload types.SensorPayload, objects []lwm2m.Lwm2mObject, err error) error {
			return nil
		},
	}

	app := application.New(dmc, msgCtx, store, false, "default", map[string]application.DeviceProfileConfig{})

	mux := http.NewServeMux()
	RegisterHandlers(ctx, mux, app, facades.New("servanet"))

	server := httptest.NewServer(mux)
	defer server.Close()

	const qalcosonicUnsupportedFramePayload = `{"devEUI":"116c52b4274f","deviceProfileName":"qalcosonic","fPort":100,"data":"70xPqOEbhNtpIe9l58zS2XBXKD/zmT1yKvbeHHBgQsfaI2c95WEiMTTTz77x9ERJ6waw"}`

	im := types.IncomingMessage{
		ID:     "123",
		Type:   "up",
		Source: "/topic/456/up",
		Data:   []byte(qalcosonicUnsupportedFramePayload),
	}
	b, _ := json.Marshal(im)

	resp, _ := testRequest(is, http.MethodPost, server.URL+"/api/v0/messages", bytes.NewBuffer(b))
	is.Equal(resp.StatusCode, http.StatusUnprocessableEntity)

	handler := mqtt.NewMessageHandler(ctx, server.URL+"/api/v0/messages")
	mqttMsg := &fakeMQTTMessage{
		topic:   "/topic/456/up",
		payload: []byte(qalcosonicUnsupportedFramePayload),
		qos:     1,
	}

	handler(nil, mqttMsg)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mqttMsg.acked.Load() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	is.Equal(mqttMsg.acked.Load(), int32(1))
}

func testSetup(t *testing.T) (*is.I, *application.AppMock, *http.ServeMux) {
	is := is.New(t)

	app := &application.AppMock{
		HandleSensorEventFunc:           func(ctx context.Context, se types.Event) error { return nil },
		HandleSensorMeasurementListFunc: func(ctx context.Context, deviceID string, pack senml.Pack) error { return nil },
	}

	mux := http.NewServeMux()
	RegisterHandlers(context.Background(), mux, app, facades.New("servanet"))

	return is, app, mux
}

func testRequest(_ *is.I, method, url string, body io.Reader) (*http.Response, string) {
	req, _ := http.NewRequest(method, url, body)
	req.Header.Set("Authorization", "Bearer token")
	resp, _ := http.DefaultClient.Do(req)
	respBody, _ := io.ReadAll(resp.Body)
	defer resp.Body.Close()

	return resp, string(respBody)
}

const senMLPayload string = `[{"bn": "urn:oma:lwm2m:ext:3303", "bt": 1677079794, "n": "0", "vs": "net:serva:iot:a81758fffe051d02"}, {"n": "5700", "v": -4.5}, {"u": "lat", "v": 62.36956}, {"u": "lon", "v": 17.31984}, {"n": "env", "vs": "air"}, {"n": "tenant", "vs": "default"}]`
const msgfromMQTT string = `{"applicationID":"102","applicationName":"3_IoT-For-Klimat","deviceName":"TLD-01","deviceProfileName":"Milesight EM400TLD","deviceProfileID":"c70ad992-b55e-4f40-804b-2ebfec18ac58","devEUI":"24e124329e090021","rxInfo":[{"gatewayID":"24e124fffef477f6","uplinkID":"68bae122-70fd-4487-866d-49ccf45e9ab4","name":"SN-LGW-047","time":"2025-04-10T11:44:01.912259Z","rssi":-110,"loRaSNR":-5.8,"location":{"latitude":62.36951,"longitude":17.32014,"altitude":273}},{"gatewayID":"fcc23dfffe0a752b","uplinkID":"058471f1-3076-47a3-9ef1-6d1ad5bd248f","name":"SN-LGW-001","rssi":-104,"loRaSNR":1.2,"location":{"latitude":62.39466886148298,"longitude":17.34076023101807,"altitude":0}}],"txInfo":{"frequency":868500000,"dr":5},"adr":true,"fCnt":45797,"fPort":85,"data":"AXVXA2c4AASCXAgFAAA=","object":{"battery":87,"distance":2140,"position":"normal","temperature":5.6},"tags":{"x_typ":"mr_hushall"}}`
const policy string = `
package example.authz

# See https://www.openpolicyagent.org/docs/latest/policy-reference/ to learn more about rego

default allow := false

allow = response {
	response := {
		"tenants": ["default"]
	}
}`
