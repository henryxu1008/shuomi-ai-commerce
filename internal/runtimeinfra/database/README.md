# Database Runtime

Owns PostgreSQL/GORM bootstrap and shared connection-pool lifecycle. The migration subpackage owns the Goose runner; application and domain owners supply their migrations.
