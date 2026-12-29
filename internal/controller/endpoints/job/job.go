// Copyright (c) 2026 John Dewey

// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:

// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.

// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

// Package job is the endpoint group for the job queue: the jobs the
// controller sent to the agents.
package job

import (
	"errors"
	"net/http"

	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var (
	// ErrNotFound is a job that is not there.
	ErrNotFound = errors.New("job not found")
	// ErrSealed is a job whose secrets are sealed to its own ID, which a
	// new job cannot carry.
	ErrSealed = errors.New("job holds sealed secrets")
	// ErrDisabled is a job of an extension that a person disabled in the
	// fleet.
	ErrDisabled = errors.New("the extension of the job is disabled")
	// ErrOutOfScope is a retry to a target outside the token's target scope.
	ErrOutOfScope = errors.New("target is outside the token's target scope")
	// ErrNotPermitted is a retry of an operation that the token does not have
	// the permission of, or that no token can send.
	ErrNotPermitted = errors.New("the token does not have the permission of the operation")
)

// retryConflict is the doc of the 409 of a retry.
const retryConflict = "The job holds secrets sealed to its own ID: send the request again " +
	"instead. Or the job runs an extension that a person disabled in the fleet."

// Group is the job group's definition.
var Group = endpoint.Register(endpoint.Define(
	"job", "Manage the jobs in the queue",
	endpoint.Area(types.AreaFleet),
	endpoint.Title("Job Management API"),
	endpoint.Tag("job_operations", "Job", "Operations related to the job queue."),
	endpoint.Uses[Deps](),
	endpoint.SubDoc("deadletter", "Read the jobs whose delivery to an agent used up its retries"),
	endpoint.Doc[types.JobStatus](
		"The status of a job, which the controller computes from what each agent did. "+
			"It is submitted, processing, completed, failed, partial_failure, skipped or "+
			"not_found. partial_failure completed on some agents and failed on others. "+
			"skipped is a job that each agent skipped. not_found is a read that found no "+
			"item: an answer, not a failure.",
	),
	endpoint.Doc[types.AgentJobStatus](
		"The status of a job on one host. The controller records submitted and retried. "+
			"An agent records acknowledged, started, pending, completed, failed, skipped or "+
			"not_found. not_found is a read that found no item. timeout is a host whose "+
			"agent did not answer in time.",
	),
	endpoint.Example[ListJobsResponse](
		"status_counts",
		`{"submitted":5,"processing":2,"completed":30,"failed":3,"partial_failure":2,"skipped":1,"not_found":4}`,
	),
	endpoint.Get[ListInput, ListJobsResponse]("list").
		Fails("a status that is not a job status", ListInput{Status: "lost"}).
		Fails("a limit below 1", ListInput{Limit: -1}).
		Fails("a limit over 100", ListInput{Limit: 101}).
		Fails("a negative offset", ListInput{Offset: -1}).
		Handle(List).
		ID("GetJobs").
		Describe("List jobs").
		Explain("Retrieve jobs, optionally filtered by status. writes=true lists only the jobs "+
			"that change a host, the jobs on the modify queue. A token with a target scope gets "+
			"only the jobs whose target is in its scope. The counts include only the jobs that "+
			"the list keeps. Each item has the hosts that the job expects and the hosts that "+
			"are done, such as 2 of 3. The arguments of command exec, the command line of "+
			"command shell and the command of docker exec and docker create are only their "+
			"length and their SHA-256.").
		Returns("A list of jobs.").
		Command("List jobs", "").
		Example("").
		Prints(sampleList).
		Example("--status completed --limit 3").
		Example("--writes --json"),
	endpoint.Get[DeadLetterListInput, DeadLetterList]("deadletters").
		Fails("a limit below 1", DeadLetterListInput{Limit: -1}).
		Fails("a limit over 100", DeadLetterListInput{Limit: 101}).
		Fails("a negative offset", DeadLetterListInput{Offset: -1}).
		Handle(DeadLetters).
		Sub("deadletter").
		Use("list").
		ID("ListDeadLetters").
		Describe("List the dead letters").
		Explain("Lists a page of the jobs whose delivery to an agent used up its retries, "+
			"newest first, from the dead letter stream, each with its job's operation, target "+
			"and error, and the count of them all. A job goes back to the queue with retry. A "+
			"token with a target scope gets only the dead letters of the jobs whose target is "+
			"in its scope, and the total counts only those.").
		Returns("A page of the dead letters.").
		Command("List the dead letters",
			"Lists the jobs whose delivery to an agent used up its retries, the newest\n"+
				"first, a page at a time with --limit and --offset. Send one back to the\n"+
				"queue with osapi client job retry --id.").
		Example("").
		Prints(sampleDeadLetters).
		Example("--limit 5").
		Example("--limit 5 --offset 5"),
	endpoint.Get[DeadLetterGetInput, DeadLetter]("deadletter").
		Fails("no sequence", DeadLetterGetInput{Seq: 0}).
		Fails("a negative sequence", DeadLetterGetInput{Seq: -1}).
		Handle(DeadLetterGet).
		Sub("deadletter").
		Use("get").
		ID("GetDeadLetter").
		Describe("Get a dead letter").
		Explain("Reads one dead letter by its sequence in the dead letter stream, with its job's "+
			"operation, target and error, also when the job is gone: the controller keeps a "+
			"record of the job of each dead letter while the job is in the store. job_status "+
			"is the status of the job while the store has it. A dead letter whose target is "+
			"outside the target scope of the token is not found.").
		Returns("The dead letter.").
		Command("Get a dead letter",
			"Shows one dead letter, by the sequence that osapi client job deadletter list\n"+
				"gives it, with the operation, the target and the error of its job, also\n"+
				"when the job is gone. While the job is in the store, job_status has its\n"+
				"status, and osapi client job get --id shows it.").
		Example("--seq 654").
		Prints(sampleDeadLetters.Items[0]).
		Errors(endpoint.NotFound(ErrNotFound,
			"The dead letter stream does not have the sequence, or the target of its job is "+
				"outside the token's target scope.")),
	endpoint.Get[GetInput, DetailResponse]("get").
		Fails("an ID that is not a UUID", GetInput{ID: invalidID}).
		Handle(Get).
		ID("GetJobByID").
		Describe("Get job detail").
		Explain("Retrieve details of a specific job by its ID. A job whose target is outside the "+
			"target scope of the token is not found. The arguments of command exec, the "+
			"command line of command shell and the command of docker exec and docker create "+
			"are only their length and their SHA-256.").
		Returns("The job details.").
		Command("Get job details and status", "").
		Example("--id 550e8400-e29b-41d4-a716-446655440000").
		Prints(sampleDetail).
		Check("client job get", "--id 550e8400-e29b-41d4-a716-446655440000",
			"id", "550e8400-e29b-41d4-a716-446655440000", "status", sampleStatus).
		Errors(endpoint.NotFound(ErrNotFound,
			"Job not found, or its target is outside the token's target scope.")),
	endpoint.Delete[DeleteInput, struct{}]("delete").
		Fails("an ID that is not a UUID", DeleteInput{ID: invalidID}).
		Handle(Delete).
		ID("DeleteJobByID").
		Describe("Delete a job").
		Explain("Delete a specific job by its ID. A job whose target is outside the target "+
			"scope of the token is not found.").
		Returns("Job deleted successfully. No content returned.").
		Status(http.StatusNoContent).
		Command("Delete a job", "The job goes from storage permanently.").
		Example("--id 550e8400-e29b-41d4-a716-446655440000").
		CheckFails("client job get", "--id 550e8400-e29b-41d4-a716-446655440000", "not found").
		Errors(endpoint.NotFound(ErrNotFound,
			"Job not found, or its target is outside the token's target scope.")),
	endpoint.Post[RetryInput, CreateJobResponse]("retry").
		Fails("an ID that is not a UUID", RetryInput{ID: invalidID}).
		Fails("a target that is not a hostname, a label or _any or _all", RetryInput{ID: "7c9e6679-7425-40de-944b-e07fc1f90ae7", Body: RetryJobRequest{TargetHostname: "web 01!"}}).
		Handle(Retry).
		Action("retry").
		ID("RetryJobByID").
		Describe("Retry a job").
		Explain("Create a new job using the same operation data as an existing job. "+
			"The original job is preserved. Returns the new job ID. The token also needs "+
			"the permission of the operation, such as `service:execute` for a job that "+
			"restarted a service.").
		Returns("The retry job was created successfully.").
		Status(http.StatusCreated).
		Location("job_id").
		Command("Retry a failed or stuck job",
			"The new job has the same operation as the old job, on the same queue. The\n"+
				"original job stays in the history. Its timeline gets a `retried` event that\n"+
				"links to the new job. A job with secrets cannot run again, because its secrets\n"+
				"are sealed to its own ID: send the request again. The token also needs the\n"+
				"permission of the operation, such as `service:execute` for a job that\n"+
				"restarted a service.").
		Example("--id 550e8400-e29b-41d4-a716-446655440000").
		Prints(sampleRetry).
		Check("client job get", "--id {out.job_id}", "id", "{out.job_id}").
		Errors(
			endpoint.NotFound(ErrNotFound,
				"Job not found, or its target is outside the token's target scope."),
			endpoint.Forbidden(ErrOutOfScope,
				"The token does not have job:write or the permission of the job's operation, "+
					"or the target is outside its target scope."),
			endpoint.Forbidden(ErrNotPermitted,
				"The token does not have job:write or the permission of the job's operation, "+
					"or the target is outside its target scope."),
			endpoint.Conflict(ErrSealed, retryConflict),
			endpoint.Conflict(ErrDisabled, retryConflict),
		),
))
