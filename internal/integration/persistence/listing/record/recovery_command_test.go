package recordpersistence

import (
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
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

	for _, tc := range []struct {
		name string
		read func() error
	}{
		{"saved target", func() error { _, _, err := readCommand(db, scope, key); return err }},
		{"color split", func() error { _, _, err := readSplit(db, scope, "command_key", key, false); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"record_id"}))
			require.ErrorIs(t, tc.read(), record.ErrNotFound)
			mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"record_id", "first_record_id"}).AddRow(key, key))
			mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			require.ErrorIs(t, tc.read(), record.ErrUnavailable)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}

}
