terraform {
  required_providers {
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 5.0"
    }
    grafana = {
      source  = "grafana/grafana"
      version = "~> 3.0"
    }
    http = {
      source  = "hashicorp/http"
      version = "~> 3.4"
    }
    postgresql = {
      source  = "cyrilgdn/postgresql"
      version = "~> 1.21"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.9.0"
    }
  }
}

provider "cloudflare" {
  api_token = local.cloudflare_api_token
}

provider "grafana" {
  alias = "homelab"
  url   = "https://grafana.homelab.haseebmajid.dev"
  auth  = local.grafana_service_account_token
}

provider "postgresql" {
  alias           = "homelab"
  host            = local.postgres_host
  port            = local.postgres_port
  database        = "postgres"
  username        = local.postgres_username
  password        = local.postgres_password
  sslmode         = "disable"
  connect_timeout = 15
  superuser       = true
}

output "banterbus_dev_database" {
  description = "Banterbus dev database name"
  value       = postgresql_database.banterbus_dev.name
}

output "banterbus_prod_database" {
  description = "Banterbus prod database name"
  value       = postgresql_database.banterbus_prod.name
}

output "banterbus_dev_username" {
  description = "Banterbus dev database username"
  value       = postgresql_role.banterbus_dev.name
}

output "banterbus_prod_username" {
  description = "Banterbus prod database username"
  value       = postgresql_role.banterbus_prod.name
}

output "banterbus_dashboard_url" {
  description = "URL to the Banter Bus dashboard in the Apps folder"
  value       = "https://grafana.homelab.haseebmajid.dev/d/${grafana_dashboard.banterbus.uid}/banter-bus"
}

