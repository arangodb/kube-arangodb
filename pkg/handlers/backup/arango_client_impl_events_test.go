//
// DISCLAIMER
//
// Copyright 2026 ArangoDB GmbH, Cologne, Germany
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// Copyright holder is ArangoDB GmbH, Cologne, Germany
//

package backup

import (
	"testing"

	"github.com/stretchr/testify/require"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	adbDriverV2Connection "github.com/arangodb/go-driver/v2/connection"

	backupApi "github.com/arangodb/kube-arangodb/pkg/apis/backup/v1"
	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_logOperation(t *testing.T) {
	client := &arangoClientBackupImpl{
		deployment: &api.ArangoDeployment{ObjectMeta: meta.ObjectMeta{Name: "deployment"}},
		backup:     &backupApi.ArangoBackup{ObjectMeta: meta.ObjectMeta{Name: "backup"}},
	}

	out := fipsLogger.Capture(t, true)

	client.logOperation("Create", "", adbDriverV2Connection.ErrorAsyncJobInProgress{})
	client.logOperation("Create", "id", nil)
	client.logOperation("Upload", "id", errors.Errorf("Broken"))

	require.Equal(t, []string{
		"data-access: Backup operation started",
		"data-access: Backup operation succeeded",
		"data-access: Backup operation failed",
	}, out.Events(t))

	for _, record := range out.EventRecords(t) {
		require.Equal(t, "deployment", record["deployment"])
		require.Equal(t, "backup", record["backup"])
	}
}
