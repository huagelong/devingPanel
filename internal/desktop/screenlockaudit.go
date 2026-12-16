package desktop

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

func recordScreenLockAudit(operation string, success bool) {
	directory, err := mygo.App.Path(mygo.PathUserData)
	if err == nil {
		err = appendScreenLockAudit(directory, operation, success)
	}
	if err != nil {
		log.Print("could not write screen lock audit event")
	}
}

func appendScreenLockAudit(directory, operation string, success bool) error {
	audit := filepath.Join(directory, "audit")
	if err := os.MkdirAll(audit, 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(audit, "events.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	result := "failure"
	if success {
		result = "success"
	}
	writeErr := json.NewEncoder(file).Encode(map[string]string{
		"time": time.Now().UTC().Format(time.RFC3339), "operation": operation,
		"subject": "screen-lock", "id": "", "stage": "completed", "result": result,
	})
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}
