//go:build deploy_signal_native

package signal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	sspb "github.com/thehappydinoa/signal-go/internal/proto/gen/signalservicepb"
	"github.com/thehappydinoa/signal-go/internal/store/memstore"
	"github.com/thehappydinoa/signal-go/internal/web"
	"google.golang.org/protobuf/proto"
)

func TestDeployNoteToSelfEncryptsSentSyncForOtherDevices(t *testing.T) {
	primary := newRecipient(t)
	var captured web.SendMessageRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/v2/keys/"+primary.aci+"/*":
			response := primary.bundleResponse()
			current := primary.bundleDevice()
			current.DeviceID = 2
			current.RegistrationID = 12345
			response.Devices = append(response.Devices, current)
			json.NewEncoder(w).Encode(response)
		case r.Method == "PUT" && r.URL.Path == "/v1/messages/"+primary.aci:
			if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
				t.Error(err)
			}
			json.NewEncoder(w).Encode(web.SendMessageResponse{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := newSenderClient(t, server.URL)
	client.acct.ACI = primary.aci
	client.acct.DeviceID = 2
	public, _ := primary.identityKey.Public.Serialize()
	private, _ := primary.identityKey.Private.Serialize()
	if err := client.stores.(*memstore.SignalStores).SetLocalIdentity(public, private, 12345); err != nil {
		t.Fatal(err)
	}
	if _, err := client.SendNoteToSelf(context.Background(), "backup alert"); err != nil {
		t.Fatal(err)
	}
	if len(captured.Messages) != 1 || captured.Messages[0].DestinationDeviceID != 1 {
		t.Fatal("sent to current device or wrong audience")
	}
	raw, err := base64.StdEncoding.DecodeString(captured.Messages[0].Content)
	if err != nil {
		t.Fatal(err)
	}
	plain := bobDecryptPreKey(t, primary, primary.aci, 2, raw)
	var content sspb.Content
	if err = proto.Unmarshal(stripContentPadding(plain), &content); err != nil {
		t.Fatal(err)
	}
	sent := content.GetSyncMessage().GetSent()
	if sent == nil || sent.GetDestinationServiceId() != primary.aci || sent.GetMessage().GetBody() != "backup alert" || sent.GetTimestamp() == 0 {
		t.Fatal("not a proper linked-device sent-sync")
	}
}

func TestDeployNoteToSelfNeverRetriesAnAmbiguousSubmission(t *testing.T) {
	primary := newRecipient(t)
	puts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			json.NewEncoder(w).Encode(primary.bundleResponse())
			return
		}
		puts++
		http.Error(w, "uncertain upstream response", http.StatusInternalServerError)
	}))
	defer server.Close()
	client := newSenderClient(t, server.URL)
	client.acct.ACI = primary.aci
	client.acct.DeviceID = 2
	public, _ := primary.identityKey.Public.Serialize()
	private, _ := primary.identityKey.Private.Serialize()
	client.stores.(*memstore.SignalStores).SetLocalIdentity(public, private, 12345)
	if _, err := client.SendNoteToSelf(context.Background(), "backup alert"); err == nil || puts != 1 {
		t.Fatal("ambiguous note-to-self submission retried", err, puts)
	}
}
