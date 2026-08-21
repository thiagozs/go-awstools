package main

import (
	"log"
	"path/filepath"
	"runtime"

	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/thiagozs/go-awstools"
	"github.com/thiagozs/go-awstools/examples/internal/exampleconfig"
)

func main() {
	env := exampleconfig.Load("estellarx")

	tools, err := awstools.NewAWSTools(env.Options()...)
	if err != nil {
		log.Fatalf("failed to create awstools: %v", err)
	}

	localFile := projectPath("assets/gopher_this_fine.png")
	remoteKey := filepath.Base(localFile)

	err = tools.UploadFileToS3WithOptions(
		env.Bucket,
		remoteKey,
		localFile,
		awstools.WithUploadContentType("image/png"),
		awstools.WithUploadMetadata(map[string]string{
			"processed-by": "go-awstools",
		}),
		awstools.WithUploadCacheControl("public, max-age=604800"),
		awstools.WithUploadACL(types.ObjectCannedACLPublicRead),
	)
	if err != nil {
		log.Fatalf("upload failed: %v", err)
	}

	log.Println("upload completed successfully")
}

func projectPath(rel string) string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return rel
	}
	base := filepath.Dir(file)
	return filepath.Join(base, rel)
}
