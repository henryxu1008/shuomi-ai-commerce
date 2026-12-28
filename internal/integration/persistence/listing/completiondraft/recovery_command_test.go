package completiondraftpersistence

import (
	"encoding/json"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	completiondraft "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/completiondraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
)

func TestOriginalCommandWithoutItsRecordIsUnavailable(t *testing.T) {
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	require.NoError(t, err)
	scope := collection.Scope{OrganizationID: "org-a", ActorID: "actor-a", MemberID: "member-a"}
	key := uuid.NewString()

	in := completiondraft.SaveInput{SourceID: uuid.NewString()}
	raw, err := json.Marshal(in)
	require.NoError(t, err)
	columns := []string{"input_json", "input_hash", "source_id", "record_id", "revision"}
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(columns))
	_, _, err = readCommand(db, scope, key)
	require.ErrorIs(t, err, preparation.ErrNotFound)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(columns).AddRow(raw, completiondraft.InputHash(in), in.SourceID, collection.StableID(scope.OrganizationID, scope.ActorID, key, "completion-record"), 1))
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	_, _, err = readCommand(db, scope, key)
	require.ErrorIs(t, err, preparation.ErrUnavailable)
	require.NoError(t, mock.ExpectationsWereMet())

}
