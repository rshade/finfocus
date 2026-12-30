# Graph fixtures

Each file is a Pulumi stack export reduced to identity and dependency fields.

The dependency fields were recorded by `pulumi preview --json` (Pulumi 3.283.0,
`aws` provider 7.51.1, YAML runtime) on 2026-12-29, against a local file backend
with placeholder credentials. Nothing was deployed. The conversion kept `urn`,
`type`, `custom`, `parent`, `provider`, `dependencies`, and
`propertyDependencies`, replaced the unknown provider ID and the project name,
gave each custom resource a made-up `id`, and dropped every input and source
position.

| File | Topology |
| --- | --- |
| `nat_private_subnet.json` | Four services in a private subnet that reaches a NAT gateway through a route table, and two instances in the public subnet of the same VPC |
| `alb_target_group.json` | An instance behind a load balancer through a target group attachment and a listener, and an unrelated instance in the same subnet |
| `bucket_object.json` | An object in a bucket, and an unrelated bucket |
| `shared_group.json` | A load balancer and two instances that share one security group and VPC |
