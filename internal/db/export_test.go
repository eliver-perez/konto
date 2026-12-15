package db

// MigrateUpTo deja que las pruebas del paquete (db_test) apliquen las migraciones solo hasta
// una versión, para sembrar datos con el esquema anterior a la migración que prueban.
var MigrateUpTo = migrateUpTo
