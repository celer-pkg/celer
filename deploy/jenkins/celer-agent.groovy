// Node job: install one node of the master.

// Run command on either a POSIX or a Windows agent (sh vs bat).
def run(String cmd) {
    if (isUnix()) {
        sh "export PATH=\"$HOME/.local/bin:\$PATH\"; ${cmd}"
    } else {
        bat "${cmd}"
    }
}

// Clean tmp files except buildtrees to reuse repo sources.
def cleanWorkspace() {
    if (isUnix()) {
        sh '''
        rm -rf celer.toml
        rm -rf installed
        rm -rf packages
        rm -rf stripped
        rm -rf toolchain_file.cmake
        rm -rf environment.sh
        rm -rf dag.json
        '''
    } else {
        bat '''
        del /F /Q "celer.toml" 2>nul
        rmdir /S /Q "installed" 2>nul
        rmdir /S /Q "packages" 2>nul
        rmdir /S /Q "stripped" 2>nul
        del /F /Q "toolchain_file.cmake" 2>nul
        del /F /Q "environment.bat" 2>nul
        del /F /Q "dag.json" 2>nul
        '''
    }
}

// Private sources over ssh: bind the Jenkins key for this build, pin bitbucket's host key and
// wire it through ~/.ssh/config, so a fresh agent/container needs no host-side ssh setup and
// no GIT_SSH_COMMAND environment variable.
def ensureGitSSH() {
    if (!isUnix()) {
        return
    }
    withCredentials([sshUserPrivateKey(credentialsId: 'git-ssh-key', keyFileVariable: 'GIT_SSH_KEY')]) {
        sh '''
            mkdir -p ~/.ssh && chmod 700 ~/.ssh
            cp -f "$GIT_SSH_KEY" ~/.ssh/celer_ci_key && chmod 600 ~/.ssh/celer_ci_key
            cat > ~/.ssh/config <<'EOF'
Host bitbucket.imotion.ai
    IdentityFile ~/.ssh/celer_ci_key
    IdentitiesOnly yes
    StrictHostKeyChecking yes
EOF
            chmod 600 ~/.ssh/config
            # echo "[HERE SHOULD BE YOUR SHA-RSA DATA]" > ~/.ssh/known_hosts # ======= please note here ======= #
            chmod 600 ~/.ssh/known_hosts
        '''
    }
}

pipeline {
    agent {
        label "celer-agent" // Case without docker.
        // docker {
        //     label 'celer-agent'
        //     image 'xxxx/celer-ci/ubuntu:22.04'
        //     args '--dns 8.8.8.8 ' + 
        //         '-v /mnt/data/jenkins_workspace/workspace/:/workspace/buildtrees ' +
        //         '-v /etc/localtime:/etc/localtime:ro ' +
        //         '-e HOME=/root ' +
        //         '-e CELER_PKGCACHE_MINIO_HOST ' +
        //         '-e CELER_PKGCACHE_MINIO_ACCESS_KEY ' +
        //         '-e CELER_PKGCACHE_MINIO_SECRET_KEY ' +
        //         '-e CELER_PKGCACHE_FS_DIR ' +
        //         '-e CELER_PKGCACHE_READONLY'
        // }
    }
	
    environment {
        FORCE_COLOR = '1' // Force Jenkins plugin AnsiColor to render color.
    }

    options {
        timeout(time: 4, unit: 'HOURS')
        buildDiscarder(logRotator(numToKeepStr: '500'))
        ansiColor('xterm')
    }

    parameters {
        string(name: 'MASTER_BUILD', description: 'celer-master build that exported dag.json')
        string(name: 'CELER_PORT', description: 'name@version to build and pass from celer-master.groovy')
        string(name: 'CELER_PLATFORM', description: 'platform from target_nodes')
        string(name: 'CELER_PROJECT', description: 'project from target_nodes')
    }

    stages {
        stage('Setup') {
            steps {
                script {
                    ensureGitSSH()
                    run 'celer upgrade'
                }
            }
        }

        stage('Install') {
            steps {
                script {
                    currentBuild.description = 
                        "platform: ${params.CELER_PLATFORM} | " + 
                        "project: ${params.CELER_PROJECT} | " +
                        "port: ${params.CELER_PORT}"

                    // Clean first: it also drops a stale dag.json, so the copy must come after.
                    cleanWorkspace() // Keep buildtrees for reuse repo sources.
                    
                    // The bind-mounted conf/ may have another owner: trust this workspace.
                    run 'git config --global --add safe.directory "*"'

                    copyArtifacts (
                        projectName: 'celer-master',
                        selector: specific(params.MASTER_BUILD),
                        filter: 'dag.json',
                    )

                    run "celer init --url=https://github.com/celer-pkg/celer-conf.git --force"
                    run "celer clean --all"
                    run "celer install --apply-dag=dag.json --prefer=source --force --clean-source ${params.CELER_PORT}"
                }
            }
        }
    }
}
