# Shipping a Kiln application

## Local and container builds

Run the following from the app root after generation.

```sh
kiln sync
go test -race ./...
npm --prefix web run build
docker build --target api -t kiln-api .
docker build --target web -t kiln-web .
```

The API image accepts serve, migrate, seed and worker. Keep the demo seed out of production. The web image includes the Kiln Node server, production dependencies and public assets. The supplied cloud templates run the web server, Go API, worker and cloudflared together on a shared network per replica. This keeps the API private and preserves the default loopback API proxy. Each replica scales as a unit. If splitting these services, supply an internal API_ORIGIN at runtime.

## Production checks

Load your deployment settings in a trusted shell and run `kiln check --deploy` from the project. It checks the environment offline and exits nonzero on failure. Set KILN_ENV=production and NODE_ENV=production. The development server refuses to start in either production mode. Use the compiled entry points.

Set KILN_ALLOWED_HOSTS on the web and API services. For example, use `shop.example.org,127.0.0.1` when the web proxy preserves the public Host and SSR uses API_ORIGIN=http://127.0.0.1:8080. Include every legitimate internal hostname. Entries match exactly, without ports or wildcards. An unset value leaves host filtering disabled for compatibility. The API exempts GET and HEAD on /healthz and /readyz for internal probes. Restrict access to these paths at the edge.

Verify TLS, credentials, allowed hosts, readiness and worker behavior in staging. The web proxy removes client-supplied forwarding headers. Apply per-IP throttling at the trusted edge. Use verified PostgreSQL TLS and secure Redis connections across networks. Keep the development server private.

For a v0.4 upgrade, schedule a coordinated cutover for all API replicas. Existing browser sessions require a fresh login. Older Redis authentication records retain their original expiration and may still be accepted as bearer credentials until expiry. Revoke legacy credentials explicitly if your policy requires immediate invalidation.

## Cloudflare

Create a remotely managed tunnel. Set a public hostname with service http://127.0.0.1:3000 and put TUNNEL_TOKEN in the cloud secret store. Replicas connect outbound. Keep inbound public ports closed. Allow outbound Cloudflare Tunnel traffic and access to registries and databases. Revalidate /_kiln assets on each release, bypass private and authenticated requests, /api, /admin, /cms-api, and previews. Do not enable HTML caching globally. Configure WAF and login throttling. Confirm streamed HTML and forwarded cookie behavior in staging.

## AWS and Azure

Run `kiln infra init aws` or `kiln infra init azure`. Each command creates an independent Terraform directory. These are application modules. Bring your own databases, network, identities, Cloudflare account, and accessible container images. The workflow assumes public GHCR images. For private images, add registry authentication to the templates.

- **AWS** supplies private_subnet_ids, security_group_id and execution_role_arn. Grant the execution role access to the referenced secrets and CloudWatch logging. Use private subnets with egress. The module creates an ECS cluster, Fargate task, service and log group with a deployment circuit breaker.
- **Azure** supplies resource_group, environment_id and identity_id. Give the user-assigned identity Key Vault secret access and use a Container Apps environment with database connectivity. The module creates a Container App without a public ingress.

Provide a secrets map from environment names to Secrets Manager ARNs or Key Vault secret IDs. DATABASE_URL, REDIS_URL and TUNNEL_TOKEN are required. MONGODB_URI is required for recommendations. For Payload also include PAYLOAD_SECRET, PAYLOAD_EDITOR_TOKEN and PAYLOAD_DATABASE_URI. Use TLS and least privilege. Pin cloudflared_image to a reviewed release digest for production. Set api_image and web_image to immutable build references. Run terraform init, validate and plan in that directory before applying.

## GitHub Actions and rollback

Create a protected production environment and require review. Configure a remote state backend in backend.tf under the selected Terraform directory. The manual Deploy workflow checks for it, verifies the selected commit belongs to main, builds two GHCR images, and runs Terraform. Set the environment secret TFVARS_AWS or TFVARS_AZURE to the JSON object containing the module inputs other than the two image names. Configure AWS_ROLE_ARN and AWS_REGION or AZURE_CLIENT_ID, AZURE_TENANT_ID and AZURE_SUBSCRIPTION_ID as environment variables in GitHub's Variables tab. Scope provider OIDC trust to this repository and environment. Configure the Azure backend to use OIDC.

The templates enable serialized startup migrations. Use backward-compatible additions. Inspect /readyz internally, check public pages, review logs and verify worker progress after release. To roll back, dispatch the workflow with a previously tested main SHA. This rebuilds the old application against its original lockfile. Keep destructive schema changes separate. Database recovery is an independent operation. For production, use immutable image digests and a staged rollout.

Infrastructure validation checks provider schemas. A live cloud rollout still requires staging, access credentials, and operator review.
