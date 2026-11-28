package dbi

import (
	"context"
	"sync"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestDbInfoCopyPublishesIndependentConnectionState(t *testing.T) {
	original := &DbInfo{dbState: newDBState(nil)}
	copied := *original
	copied.setDB(nil)
	require.NotSame(t, original.dbState, copied.dbState, "按值复制后的 DbInfo 不得共享可变连接状态")
}

func TestDbConnConcurrentCloseAndQuery(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery("SELECT 1").WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(1))
	mock.ExpectClose()
	conn := &DbConn{Id: "race-close", Info: &DbInfo{Type: "postgres", dbState: newDBState(db)}}

	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_ = conn.Close()
	}()
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 20; i++ {
			_, _, _ = conn.QueryContext(context.Background(), "SELECT 1")
		}
	}()
	close(start)
	wg.Wait()

	if conn.Info.GetDb() != nil {
		t.Fatal("Close must atomically detach the pool from DbInfo")
	}
}
