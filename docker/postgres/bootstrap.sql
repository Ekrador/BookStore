SELECT format('CREATE ROLE %I WITH LOGIN PASSWORD %L', :'catalog_user', :'catalog_password')
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = :'catalog_user')
\gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'catalog_db', :'catalog_user')
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = :'catalog_db')
\gexec
SELECT format('ALTER DATABASE %I OWNER TO %I', :'catalog_db', :'catalog_user')
\gexec

SELECT format('CREATE ROLE %I WITH LOGIN PASSWORD %L', :'orders_user', :'orders_password')
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = :'orders_user')
\gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'orders_db', :'orders_user')
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = :'orders_db')
\gexec
SELECT format('ALTER DATABASE %I OWNER TO %I', :'orders_db', :'orders_user')
\gexec

SELECT format('CREATE ROLE %I WITH LOGIN PASSWORD %L', :'payments_user', :'payments_password')
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = :'payments_user')
\gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'payments_db', :'payments_user')
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = :'payments_db')
\gexec
SELECT format('ALTER DATABASE %I OWNER TO %I', :'payments_db', :'payments_user')
\gexec

SELECT format('CREATE ROLE %I WITH LOGIN PASSWORD %L', :'delivery_user', :'delivery_password')
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = :'delivery_user')
\gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'delivery_db', :'delivery_user')
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = :'delivery_db')
\gexec
SELECT format('ALTER DATABASE %I OWNER TO %I', :'delivery_db', :'delivery_user')
\gexec
