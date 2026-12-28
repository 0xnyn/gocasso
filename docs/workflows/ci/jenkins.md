---
title: "Jenkins"
description: "A declarative pipeline that draws in the gocasso container."
---

Use this on Jenkins with the Docker Pipeline plugin and an agent that runs Docker.

<Note>

gocasso has no release yet. The action, images and versions on this page exist from the first one on. Until then, [build gocasso](../../guide/start/install.md) from the source to try the commands.

</Note>

Both pipelines come from the [recipe](https://github.com/0xnyn/gocasso/blob/main/integrations/ci/Jenkinsfile), with the stages of one way each.

## The smallest pipeline

gocasso plans by itself, in a copy of the folder, with `--mockcreds`.

[//]: # (from: integrations/ci/Jenkinsfile)

```groovy
pipeline {
  agent {
    docker {
      image 'ghcr.io/0xnyn/gocasso:0.1.0-alpha.1-terraform'
      args '--entrypoint='
    }
  }
  environment {
    HOME = "${WORKSPACE_TMP}"
  }
  stages {
    stage('Diagram from source') {
      steps {
        sh 'gocasso draw --source infra --mockcreds --format svg,png --outfile architecture.svg'
      }
    }
  }
  post {
    success {
      archiveArtifacts artifacts: 'architecture.svg, architecture.png'
    }
  }
}
```

`args '--entrypoint='` is needed because Jenkins starts the container with `cat`, which the entry point of the image would take for a command of gocasso. Jenkins also runs it as its own user, who has no home folder in the image, so `HOME` is set.

## With a plan file

[//]: # (from: integrations/ci/Jenkinsfile)

```groovy
pipeline {
  agent {
    docker {
      image 'ghcr.io/0xnyn/gocasso:0.1.0-alpha.1-terraform'
      args '--entrypoint='
    }
  }
  environment {
    HOME = "${WORKSPACE_TMP}"
  }
  stages {
    stage('Plan') {
      steps {
        dir('infra') {
          sh '''
            terraform init -input=false
            terraform plan -input=false -lock=false -out=tfplan
            terraform show -json tfplan >plan.json
            terraform graph >graph.dot
          '''
        }
      }
    }
    stage('Diagram') {
      steps {
        sh 'gocasso draw --source infra --planfile infra/plan.json --graphfile infra/graph.dot --format svg,png --outfile architecture.svg'
      }
    }
  }
  post {
    success {
      archiveArtifacts artifacts: 'architecture.svg, architecture.png'
    }
    always {
      sh 'rm -f infra/tfplan infra/plan.json' // a plan can contain secrets
    }
  }
}
```

Give the `Plan` stage your cloud credentials, for instance with the `credentials` helper in an `environment` block of that stage. `post` removes the plan files at the end, as they can contain secrets.

## Where the picture goes

`archiveArtifacts` keeps `architecture.svg` and `architecture.png` with the build. The recipe does not comment on pull requests.

## Notes

- Limit the whole run with `options` and `timeout`, longer than the gocasso limit, see [timeouts](./limits.md#timeouts).
- To skip builds that do not change the code, use `when` with `changeset` on the stages.

## Next

- [Exit codes, limits and timeouts](./limits.md)
- [Install in runners and containers](./runners.md)
