variable "name" {
  description = "Prefix of all names"
  type        = string
  default     = "shop"
}

variable "image" {
  description = "Container image of the API"
  type        = string
  default     = "public.ecr.aws/nginx/nginx:stable"
}

# Written out, not looked up: a data source such as aws_availability_zones asks
# AWS, and then this could not be planned without credentials.
variable "zones" {
  description = "Availability zones, with the address ranges of their subnets"
  type = list(object({
    zone    = string
    public  = string
    private = string
  }))
  default = [
    { zone = "eu-west-1a", public = "10.20.0.0/24", private = "10.20.10.0/24" },
    { zone = "eu-west-1b", public = "10.20.1.0/24", private = "10.20.11.0/24" },
    { zone = "eu-west-1c", public = "10.20.2.0/24", private = "10.20.12.0/24" },
  ]
}

variable "db_password" {
  description = "Password of the database"
  type        = string
  sensitive   = true
  default     = "example-only-not-a-secret"
}
