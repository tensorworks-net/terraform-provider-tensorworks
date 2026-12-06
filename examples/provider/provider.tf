terraform {
  required_providers {
    tensorworks = { source = "tensorworks-net/tensorworks" }
  }
}

# The token comes from TENSORWORKS_AGENT_TOKEN when it isn't set here.
provider "tensorworks" {}
