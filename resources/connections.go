package resources

import (
	"context"
	"database/sql"
	"stocky-trade/migrations"

	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
)


var Db *sql.DB
var Rdb *redis.Client

func InitConnection() error {
	if err := connectPostgres(); err != nil {
		logrus.Error("Unable to connect Db ", err)
		return err
	}

	if err := runMigrations(context.Background(), Db, "migrations"); err != nil {
		logrus.Error("Unable to run migrations ", err)
		return err
	}

	if err := migrations.SeedData(Db); err != nil {
		logrus.Error("Unable to seed data ", err)
		return err
	}

	if err := connectRedis(); err != nil {
		logrus.Error("Unable to connect Redis ", err)
		return err
	}
	return nil
}

func CloseConnection() {
	Db.Close()
	Rdb.Close()
}