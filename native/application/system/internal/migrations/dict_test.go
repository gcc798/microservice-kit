package migrations

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/gcc798/microservice-kit/application/system/internal/domain"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// TestDictionaryWrites 在临时表中验证树结构、递归删除及请求取消，不改动已有数据。
func TestDictionaryWrites(t *testing.T) {
	dsn := os.Getenv("MS_K_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("MS_K_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := Up(pool); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"batch", "cycle", "cancel", "existingCycle"} {
		t.Run(name, func(t *testing.T) {
			tx := db.Begin()
			defer tx.Rollback()
			for _, sql := range []string{
				"CREATE TEMP TABLE s_dict_data (LIKE public.s_dict_data INCLUDING ALL) ON COMMIT DROP",
				"INSERT INTO s_dict_data (id,parent_id,dict_type,dict_value) VALUES (1,0,'test','a'),(2,1,'test','b'),(3,2,'test','c'),(4,0,'test','d'),(5,0,'test','e')",
			} {
				if err := tx.Exec(sql).Error; err != nil {
					t.Fatal(err)
				}
			}
			s := system.NewDictService(tx)
			want := 5
			switch name {
			case "batch":
				if err := s.BatchDelete(t.Context(), []int64{1, 2, 4}); err != nil {
					t.Fatal(err)
				}
				want = 1
			case "cycle":
				if err := s.Update(t.Context(), &system.UpdateDictRequest{ID: 1, ParentID: 3, DictType: "test", DictValue: "a"}); err == nil {
					t.Fatal("允许将根字典移到后代下")
				}
			case "cancel":
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				if err := s.Delete(ctx, 4); !errors.Is(err, context.Canceled) {
					t.Fatalf("请求取消后仍执行删除: %v", err)
				}
			case "existingCycle":
				if err := tx.Exec("SET LOCAL statement_timeout = '1s'").Error; err != nil {
					t.Fatal(err)
				}
				if err := tx.Exec("UPDATE s_dict_data SET parent_id=3 WHERE id=1").Error; err != nil {
					t.Fatal(err)
				}
				if err := s.Delete(t.Context(), 1); err != nil {
					t.Fatal(err)
				}
				want = 2
			}
			var n int
			if err := tx.Raw("SELECT count(*) FROM s_dict_data").Scan(&n).Error; err != nil || n != want {
				t.Fatalf("剩余 %d 条，期望 %d 条: %v", n, want, err)
			}
		})
	}
}
