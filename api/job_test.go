// Copyright 2022 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cezarsa/form"
	"github.com/tsuru/config"

	"github.com/tsuru/tsuru/auth"
	"github.com/tsuru/tsuru/db/storagev2"
	"github.com/tsuru/tsuru/event/eventtest"
	"github.com/tsuru/tsuru/job"
	"github.com/tsuru/tsuru/permission"
	"github.com/tsuru/tsuru/permission/permissiontest"
	"github.com/tsuru/tsuru/provision"
	"github.com/tsuru/tsuru/provision/pool"
	"github.com/tsuru/tsuru/provision/provisiontest"
	"github.com/tsuru/tsuru/service"
	"github.com/tsuru/tsuru/servicemanager"
	apiTypes "github.com/tsuru/tsuru/types/api"
	appTypes "github.com/tsuru/tsuru/types/app"
	authTypes "github.com/tsuru/tsuru/types/auth"
	bindTypes "github.com/tsuru/tsuru/types/bind"
	jobTypes "github.com/tsuru/tsuru/types/job"
	logTypes "github.com/tsuru/tsuru/types/log"
	permTypes "github.com/tsuru/tsuru/types/permission"
	provTypes "github.com/tsuru/tsuru/types/provision"
	"github.com/tsuru/tsuru/types/quota"
	"github.com/tsuru/tsuru/types/secret"
	tagTypes "github.com/tsuru/tsuru/types/tag"
	mongoBSON "go.mongodb.org/mongo-driver/bson"
	check "gopkg.in/check.v1"
)

func (s *S) TestDeleteCronjobAdminAuthorized(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j := jobTypes.Job{
		Name:      "this-is-a-cronjob",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j, user)
	c.Assert(err, check.IsNil)
	myJob, err := servicemanager.Job.GetByName(context.TODO(), j.Name)
	c.Assert(err, check.IsNil)
	ij := inputJob{
		Name:      "this-is-a-cronjob",
		TeamOwner: myJob.TeamOwner,
		Pool:      "test1",
	}
	var buffer bytes.Buffer
	err = json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("DELETE", fmt.Sprintf("/jobs/%s", ij.Name), &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
}

func (s *S) TestDeleteCronjob(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j := &jobTypes.Job{
		Name:      "my-cron",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), j, user)
	c.Assert(err, check.IsNil)
	myJob, err := servicemanager.Job.GetByName(context.TODO(), j.Name)
	c.Assert(err, check.IsNil)
	ij := inputJob{
		Name:      myJob.Name,
		TeamOwner: myJob.TeamOwner,
		Pool:      myJob.Pool,
	}
	var buffer bytes.Buffer
	err = json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("DELETE", fmt.Sprintf("/jobs/%s", ij.Name), &buffer)
	c.Assert(err, check.IsNil)
	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermJobDelete,
		Context: permission.Context(permTypes.CtxTeam, s.team.Name),
	})
	request.Header.Set("Authorization", "b "+token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	c.Assert(eventtest.EventDesc{
		Target: jobTarget("my-cron"),
		Owner:  token.GetUserName(),
		Kind:   "job.delete",
	}, eventtest.HasEvent)
}

func (s *S) TestDeleteCronjobNotFound(c *check.C) {
	job := inputJob{
		Name:      "unknown",
		TeamOwner: "unknown",
		Schedule:  "* * * * *",
	}
	var buffer bytes.Buffer
	err := json.NewEncoder(&buffer).Encode(job)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("DELETE", fmt.Sprintf("/jobs/%s", job.Name), &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusNotFound)
	c.Assert(recorder.Body.String(), check.Equals, "Job unknown not found.\n")
}

func (s *S) TestCreateFullyFeaturedCronjob(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j := inputJob{
		Name:        "full-cron",
		TeamOwner:   s.team.Name,
		Pool:        "test1",
		Plan:        "default-plan",
		Description: "some description",
		Metadata: appTypes.Metadata{
			Labels: []appTypes.MetadataItem{
				{
					Name:  "label1",
					Value: "value1",
				},
			},
			Annotations: []appTypes.MetadataItem{
				{
					Name:  "annotation1",
					Value: "value2",
				},
			},
		},
		Container: jobTypes.ContainerInfo{
			OriginalImageSrc: "busybox:1.28",
			Command:          []string{"/bin/sh", "-c", "echo Hello!"},
		},
		Schedule:          "* * * * *",
		Manual:            false,
		ConcurrencyPolicy: func() *string { s := "Allow"; return &s }(),
	}
	var buffer bytes.Buffer
	err := json.NewEncoder(&buffer).Encode(j)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("POST", "/jobs", &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermJobCreate,
		Context: permission.Context(permTypes.CtxTeam, s.team.Name),
	})
	s.mockService.UserQuota.OnInc = func(item quota.QuotaItem, q int) error {
		c.Assert(item.GetName(), check.Equals, token.GetUserName())
		return nil
	}
	request.Header.Set("Authorization", "b "+token.GetValue())
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusCreated)
	var obtained map[string]string
	err = json.Unmarshal(recorder.Body.Bytes(), &obtained)
	c.Assert(err, check.IsNil)
	c.Assert(obtained["status"], check.DeepEquals, "success")
	jobName, ok := obtained["jobName"]
	c.Assert(ok, check.Equals, true)
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/json")
	var gotJob jobTypes.Job

	jobsCollection, err := storagev2.JobsCollection()
	c.Assert(err, check.IsNil)

	err = jobsCollection.FindOne(context.TODO(), mongoBSON.M{"name": jobName, "teamowner": s.team.Name}).Decode(&gotJob)
	c.Assert(err, check.IsNil)
	expectedJob := jobTypes.Job{
		Name:      obtained["jobName"],
		TeamOwner: s.team.Name,
		Owner:     "majortom@groundcontrol.com",
		Plan: appTypes.Plan{
			Name:    "default-plan",
			Memory:  1024,
			Default: true,
		},
		Tags: []string{},
		Metadata: appTypes.Metadata{
			Labels: []appTypes.MetadataItem{
				{
					Name:  "label1",
					Value: "value1",
				},
			},
			Annotations: []appTypes.MetadataItem{
				{
					Name:  "annotation1",
					Value: "value2",
				},
			},
		},
		Pool:        "test1",
		Description: "some description",
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
		Spec: jobTypes.JobSpec{
			Container: jobTypes.ContainerInfo{
				OriginalImageSrc: "busybox:1.28",
				Command:          []string{"/bin/sh", "-c", "echo Hello!"},
			},
			Schedule:              "* * * * *",
			ActiveDeadlineSeconds: func() *int64 { v := int64(0); return &v }(),
			ConcurrencyPolicy:     func() *string { s := "Allow"; return &s }(),
			ServiceEnvs:           []bindTypes.ServiceEnvVar{},
			Envs:                  []bindTypes.EnvVar{},
		},
	}
	c.Assert(gotJob, check.DeepEquals, expectedJob)
}

func (s *S) TestCreateManualJob(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j := inputJob{
		Name:      "manual-job",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Plan:      "default-plan",
		Container: jobTypes.ContainerInfo{
			OriginalImageSrc: "busybox:1.28",
			Command:          []string{"/bin/sh", "-c", "echo Hello!"},
		},
		ActiveDeadlineSeconds: func() *int64 { i := int64(-1); return &i }(),
		Manual:                true,
	}
	var buffer bytes.Buffer
	err := json.NewEncoder(&buffer).Encode(j)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("POST", "/jobs", &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermJobCreate,
		Context: permission.Context(permTypes.CtxTeam, s.team.Name),
	})
	s.mockService.UserQuota.OnInc = func(item quota.QuotaItem, q int) error {
		c.Assert(item.GetName(), check.Equals, token.GetUserName())
		return nil
	}
	request.Header.Set("Authorization", "b "+token.GetValue())
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusCreated)
	var obtained map[string]string
	err = json.Unmarshal(recorder.Body.Bytes(), &obtained)
	c.Assert(err, check.IsNil)
	c.Assert(obtained["status"], check.DeepEquals, "success")
	jobName, ok := obtained["jobName"]
	c.Assert(ok, check.Equals, true)
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/json")
	var gotJob jobTypes.Job

	jobsCollection, err := storagev2.JobsCollection()
	c.Assert(err, check.IsNil)

	err = jobsCollection.FindOne(context.TODO(), mongoBSON.M{"name": jobName, "teamowner": s.team.Name}).Decode(&gotJob)
	c.Assert(err, check.IsNil)
	expectedJob := jobTypes.Job{
		Name:      obtained["jobName"],
		TeamOwner: s.team.Name,
		Owner:     "majortom@groundcontrol.com",
		Plan: appTypes.Plan{
			Name:    "default-plan",
			Memory:  1024,
			Default: true,
		},
		Tags: []string{},
		Pool: "test1",
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
		Metadata: appTypes.Metadata{
			Labels:      []appTypes.MetadataItem{},
			Annotations: []appTypes.MetadataItem{},
		},
		Spec: jobTypes.JobSpec{
			Container: jobTypes.ContainerInfo{
				OriginalImageSrc: "busybox:1.28",
				Command:          []string{"/bin/sh", "-c", "echo Hello!"},
			},
			Schedule: "* * 31 2 *",
			Manual:   true,
			ActiveDeadlineSeconds: func() *int64 {
				v := int64(0)
				return &v
			}(),

			ServiceEnvs: []bindTypes.ServiceEnvVar{},
			Envs:        []bindTypes.EnvVar{},
		},
	}
	c.Assert(gotJob, check.DeepEquals, expectedJob)
}

func (s *S) TestCreateCronjobNoName(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j := inputJob{TeamOwner: s.team.Name, Schedule: "* * * * *"}
	var buffer bytes.Buffer
	err := json.NewEncoder(&buffer).Encode(j)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("POST", "/jobs", &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermJobCreate,
		Context: permission.Context(permTypes.CtxTeam, s.team.Name),
	})
	request.Header.Set("Authorization", "b "+token.GetValue())
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Body.String(), check.Equals, "tsuru failed to create job \"\": your job should have at most 40 characters, containing only lower case letters, numbers or dashes, starting with a letter.\n")
	c.Assert(recorder.Code, check.Equals, http.StatusBadRequest)
}

func (s *S) TestCreateCronjobAndManualReturnConflict(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j := inputJob{Name: "manualAndCronjob", TeamOwner: s.team.Name, Schedule: "* * * * *", Manual: true}
	var buffer bytes.Buffer
	err := json.NewEncoder(&buffer).Encode(j)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("POST", "/jobs", &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermJobCreate,
		Context: permission.Context(permTypes.CtxTeam, s.team.Name),
	})
	request.Header.Set("Authorization", "b "+token.GetValue())
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Body.String(), check.Equals, "you can't set schedule and manual job at the same time\n")
	c.Assert(recorder.Code, check.Equals, http.StatusConflict)
}

func (s *S) TestUpdateCronjob(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Name:      "cron",
		Spec: jobTypes.JobSpec{
			Schedule:              "* * * * *",
			ActiveDeadlineSeconds: func() *int64 { i := int64(36); return &i }(),
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	gotJob, err := servicemanager.Job.GetByName(context.TODO(), j1.Name)
	c.Assert(err, check.IsNil)
	c.Assert(gotJob.Spec.Container, check.DeepEquals, jobTypes.ContainerInfo{
		OriginalImageSrc: "busybox:1.28",
		Command:          []string{},
	})
	c.Assert(gotJob.Spec.Schedule, check.DeepEquals, "* * * * *")
	ij := inputJob{
		Name:        j1.Name,
		TeamOwner:   s.team.Name,
		Pool:        "test1",
		Plan:        "default-plan",
		Description: "some description",
		Metadata: appTypes.Metadata{
			Labels: []appTypes.MetadataItem{
				{
					Name:  "label1",
					Value: "value1",
				},
			},
			Annotations: []appTypes.MetadataItem{
				{
					Name:  "annotation1",
					Value: "value2",
				},
			},
		},
		Container: jobTypes.ContainerInfo{
			OriginalImageSrc: "busybox:1.28",
			Command:          []string{"/bin/sh", "-c", "echo Hello!"},
		},
		Schedule: "*/15 * * * *",
		ActiveDeadlineSeconds: func() *int64 {
			v := int64(0)
			return &v
		}(),
	}
	var buffer bytes.Buffer
	err = json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("PUT", fmt.Sprintf("/jobs/%s", ij.Name), &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusAccepted)
	gotJob, err = servicemanager.Job.GetByName(context.TODO(), j1.Name)
	c.Assert(err, check.IsNil)
	expectedJob := jobTypes.Job{
		Name:      j1.Name,
		TeamOwner: s.team.Name,
		Owner:     "super-root-toremove@groundcontrol.com",
		Plan: appTypes.Plan{
			Name:    "default-plan",
			Memory:  1024,
			Default: true,
		},
		Tags: []string{},
		Metadata: appTypes.Metadata{
			Labels: []appTypes.MetadataItem{
				{
					Name:  "label1",
					Value: "value1",
				},
			},
			Annotations: []appTypes.MetadataItem{
				{
					Name:  "annotation1",
					Value: "value2",
				},
			},
		},
		Pool:        "test1",
		Description: "some description",
		Spec: jobTypes.JobSpec{
			Container: jobTypes.ContainerInfo{
				OriginalImageSrc: "busybox:1.28",
				Command:          []string{"/bin/sh", "-c", "echo Hello!"},
			},
			Schedule: "*/15 * * * *",
			ActiveDeadlineSeconds: func() *int64 {
				v := int64(0)
				return &v
			}(),
			ServiceEnvs: []bindTypes.ServiceEnvVar{},
			Envs:        []bindTypes.EnvVar{},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	c.Assert(*gotJob, check.DeepEquals, expectedJob)
}

func (s *S) TestKillJob(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Name:      "job1",
		Spec: jobTypes.JobSpec{
			Schedule:              "* * * * *",
			ActiveDeadlineSeconds: func() *int64 { i := int64(36); return &i }(),
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	gotJob, err := servicemanager.Job.GetByName(context.TODO(), j1.Name)
	c.Assert(err, check.IsNil)
	c.Assert(gotJob.Spec.Container, check.DeepEquals, jobTypes.ContainerInfo{OriginalImageSrc: "busybox:1.28", Command: []string{}})
	c.Assert(gotJob.Spec.Schedule, check.DeepEquals, "* * * * *")
	var buffer bytes.Buffer
	request, err := http.NewRequest("DELETE", "/jobs/job1/units/unit2", &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
}

func (s *S) TestKillJobUnitNotFound(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Name:      "job1",
		Spec: jobTypes.JobSpec{
			Schedule:              "* * * * *",
			ActiveDeadlineSeconds: func() *int64 { i := int64(36); return &i }(),
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	gotJob, err := servicemanager.Job.GetByName(context.TODO(), j1.Name)
	c.Assert(err, check.IsNil)
	c.Assert(gotJob.Spec.Container, check.DeepEquals, jobTypes.ContainerInfo{OriginalImageSrc: "busybox:1.28", Command: []string{}})
	c.Assert(gotJob.Spec.Schedule, check.DeepEquals, "* * * * *")
	var buffer bytes.Buffer
	request, err := http.NewRequest("DELETE", "/jobs/job1/units/unit1", &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusNotFound)
}

func (s *S) TestUpdateCronjobNotFound(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	ij := inputJob{
		Name: "i-dont-exist",
		Container: jobTypes.ContainerInfo{
			OriginalImageSrc: "ubuntu:latest",
			Command:          []string{"echo", "hello world"},
		},
		Schedule: "* * * */15 *",
	}
	var buffer bytes.Buffer
	err := json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("PUT", fmt.Sprintf("/jobs/%s", ij.Name), &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusNotFound)
	c.Assert(recorder.Body.String(), check.DeepEquals, "Job i-dont-exist not found.\n")
}

func (s *S) TestUpdateCronjobInvalidSchedule(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Name:      "cron",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	_, err = servicemanager.Job.GetByName(context.TODO(), j1.Name)
	c.Assert(err, check.IsNil)
	ij := inputJob{
		Name:     "cron",
		Schedule: "invalid",
	}
	var buffer bytes.Buffer
	err = json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("PUT", fmt.Sprintf("/jobs/%s", ij.Name), &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusBadRequest)
	c.Assert(recorder.Body.String(), check.DeepEquals, "invalid schedule\n")
}

func (s *S) TestUpdateCronjobChangePool(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Name:      "cron",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Container: jobTypes.ContainerInfo{
				OriginalImageSrc: "busybox:1.28",
			},
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	_, err = servicemanager.Job.GetByName(context.TODO(), j1.Name)
	c.Assert(err, check.IsNil)
	ij := inputJob{
		Pool: "test2",
	}
	var buffer bytes.Buffer
	err = json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("PUT", fmt.Sprintf("/jobs/%s", j1.Name), &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusBadRequest)
	c.Assert(recorder.Body.String(), check.DeepEquals, "Update pool is not implemented yet\n")
}

func (s *S) TestUpdateCronjobInvalidTeam(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Name:      "cron",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	_, err = servicemanager.Job.GetByName(context.TODO(), j1.Name)
	c.Assert(err, check.IsNil)
	ij := inputJob{
		Name:      "cron",
		TeamOwner: "invalid",
	}
	var buffer bytes.Buffer
	err = json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("PUT", fmt.Sprintf("/jobs/%s", ij.Name), &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusBadRequest)
	c.Assert(recorder.Body.String(), check.DeepEquals, "Job team owner \"invalid\" has no access to pool \"test1\"\n")
}

func (s *S) TestUpdateCronjobAndManualReturnConflict(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Name:      "cron",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	_, err = servicemanager.Job.GetByName(context.TODO(), j1.Name)
	c.Assert(err, check.IsNil)
	ij := inputJob{
		Name:     "cron",
		Manual:   true,
		Schedule: "*/5 * * * *",
	}
	var buffer bytes.Buffer
	err = json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("PUT", fmt.Sprintf("/jobs/%s", ij.Name), &buffer)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusConflict)
	c.Assert(recorder.Body.String(), check.DeepEquals, "you can't set schedule and manual job at the same time\n")
}

func (s *S) TestTriggerCronjob(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Name:      "manual-job",
		Spec: jobTypes.JobSpec{
			Schedule: "* */15 * * *",
			Container: jobTypes.ContainerInfo{
				OriginalImageSrc: "ubuntu:latest",
				Command:          []string{"echo", "hello world"},
			},
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("POST", fmt.Sprintf("/jobs/%s/trigger", j1.Name), nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
}

func (s *S) TestJobList(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		Name:      "j1",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	j2 := jobTypes.Job{
		Name:      "j2",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "*/2 * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	j3 := jobTypes.Job{
		Name:      "j3",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "*/3 * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j2, user)
	c.Assert(err, check.IsNil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j3, user)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("GET", "/jobs", nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	jobs := []jobTypes.Job{}
	err = json.Unmarshal(recorder.Body.Bytes(), &jobs)
	c.Assert(err, check.IsNil)
	c.Assert(len(jobs), check.Equals, 3)
}

func (s *S) TestJobListEmptyIfNowOwner(c *check.C) {
	differentTeam := authTypes.Team{Name: "team2"}
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	j1 := jobTypes.Job{
		Name:      "j1",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	j2 := jobTypes.Job{
		Name:      "j2",
		TeamOwner: differentTeam.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "*/2 * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}

	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)

	_, newToken := permissiontest.CustomUserWithPermission(c, nativeScheme, "custom-user-toremove", permTypes.Permission{
		Scheme:  permission.PermJob,
		Context: permission.Context(permTypes.CtxTeam, differentTeam.Name),
	})
	user2, err := newToken.User(context.TODO())
	c.Assert(err, check.IsNil)

	//make sure the user2 team has access to the test1 pool
	s.mockService.Team.OnList = func() ([]authTypes.Team, error) {
		return []authTypes.Team{{Name: differentTeam.Name}}, nil
	}
	s.mockService.Team.OnFindByName = func(_ string) (*authTypes.Team, error) {
		return &authTypes.Team{Name: differentTeam.Name}, nil
	}

	err = servicemanager.Job.CreateJob(context.TODO(), &j2, user2)
	c.Assert(err, check.IsNil)

	//get job list with newToken that has only access to jobs from own team
	request, err := http.NewRequest("GET", "/jobs", nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+newToken.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	jobs := []jobTypes.Job{}
	err = json.Unmarshal(recorder.Body.Bytes(), &jobs)
	c.Assert(err, check.IsNil)
	c.Assert(len(jobs), check.Equals, 1)
}

func (s *S) TestJobListFilterByName(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		Name:      "j1",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	j2 := jobTypes.Job{
		Name:      "j2",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "*/2 * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	j3 := jobTypes.Job{
		Name:      "j3",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "*/3 * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j2, user)
	c.Assert(err, check.IsNil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j3, user)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("GET", "/jobs?name=j3", nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	jobs := []jobTypes.Job{}
	err = json.Unmarshal(recorder.Body.Bytes(), &jobs)
	c.Assert(err, check.IsNil)
	c.Assert(len(jobs), check.Equals, 1)
	c.Assert(jobs[0].Name, check.Equals, "j3")
}

func (s *S) TestJobListFilterByTeamowner(c *check.C) {
	team := authTypes.Team{Name: "angra"}
	s.mockService.Team.OnList = func() ([]authTypes.Team, error) {
		return []authTypes.Team{team, {Name: s.team.Name}}, nil
	}
	s.mockService.Team.OnFindByName = func(name string) (*authTypes.Team, error) {
		return &authTypes.Team{Name: name}, nil
	}
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		Name:      "j1",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	j2 := jobTypes.Job{
		Name:      "j2",
		TeamOwner: team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "*/2 * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	j3 := jobTypes.Job{
		Name:      "j3",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "*/3 * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j2, user)
	c.Assert(err, check.IsNil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j3, user)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("GET", "/jobs?teamOwner=angra", nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	jobs := []jobTypes.Job{}
	err = json.Unmarshal(recorder.Body.Bytes(), &jobs)
	c.Assert(err, check.IsNil)
	c.Assert(len(jobs), check.Equals, 1)
	c.Assert(jobs[0].Name, check.Equals, "j2")
}

func (s *S) TestJobListFilterByOwner(c *check.C) {
	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermAppRead,
		Context: permission.Context(permTypes.CtxGlobal, ""),
	})
	u, _ := token.User(context.TODO())
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		Name:      "j1",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	j2 := jobTypes.Job{
		Name:      "j2",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "*/2 * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	j3 := jobTypes.Job{
		Name:      "j3",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "*/3 * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j2, user)
	c.Assert(err, check.IsNil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j3, u)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("GET", fmt.Sprintf("/jobs?owner=%s", u.Email), nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	jobs := []jobTypes.Job{}
	err = json.Unmarshal(recorder.Body.Bytes(), &jobs)
	c.Assert(err, check.IsNil)
	c.Assert(len(jobs), check.Equals, 1)
	c.Assert(jobs[0].Name, check.Equals, "j3")
}

func (s *S) TestJobListFilterPool(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		Name:      "j1",
		TeamOwner: s.team.Name,
		Pool:      "pool1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	j2 := jobTypes.Job{
		Name:      "j2",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "*/2 * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	j3 := jobTypes.Job{
		Name:      "j3",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "*/3 * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j2, user)
	c.Assert(err, check.IsNil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j3, user)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("GET", "/jobs?pool=pool1", nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	jobs := []jobTypes.Job{}
	err = json.Unmarshal(recorder.Body.Bytes(), &jobs)
	c.Assert(err, check.IsNil)
	c.Assert(len(jobs), check.Equals, 1)
	c.Assert(jobs[0].Name, check.Equals, j1.Name)
}

func (s *S) TestJobInfo(c *check.C) {
	config.Set("jobs:dashboard-url:template", "http://mydashboard.com/jobs/{{.Job.Name}}")
	defer config.Unset("jobs:dashboard-url:template")

	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})

	prevClusterService := servicemanager.Cluster
	servicemanager.Cluster = &provTypes.MockClusterService{
		OnFindByPool: func(provisioner, pool string) (*provTypes.Cluster, error) {

			c.Assert(provisioner, check.Equals, "jobProv")
			c.Assert(pool, check.Equals, "pool1")

			return &provTypes.Cluster{
				Name: "cluster1",
			}, nil
		},
	}

	defer func() {
		servicemanager.Cluster = prevClusterService
	}()

	sInstance := service.ServiceInstance{
		Name:        "j1sql",
		ServiceName: "mysql",
		Tags:        []string{},
		Teams:       []string{s.team.Name},
		Jobs:        []string{"j1"},
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), &sInstance)
	c.Assert(err, check.IsNil)

	defer provision.Unregister("jobProv")
	j1 := jobTypes.Job{
		Name:      "j1",
		TeamOwner: s.team.Name,
		Pool:      "pool1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("GET", fmt.Sprintf("/jobs/%s", j1.Name), nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	var result jobTypes.JobInfo
	err = json.Unmarshal(recorder.Body.Bytes(), &result)
	c.Assert(err, check.IsNil)
	c.Assert(result.Cluster, check.Equals, "cluster1")
	c.Assert(result.DashboardURL, check.Equals, "http://mydashboard.com/jobs/j1")
	c.Assert(s.team.Name, check.DeepEquals, result.Job.TeamOwner)
	c.Assert(j1.Pool, check.DeepEquals, result.Job.Pool)
	c.Assert("default-plan", check.DeepEquals, result.Job.Plan.Name)
	c.Assert(s.user.Email, check.DeepEquals, result.Job.Owner)
	c.Assert([]bindTypes.ServiceInstanceBind{
		{Service: "mysql", Instance: "j1sql", Plan: ""},
	}, check.DeepEquals, result.ServiceInstanceBinds)
}

func (s *S) TestSuccessfulJobServiceInstanceBind(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"DATABASE_USER":"admin","DATABASE_PASSWORD":"secret"}`))
	}))
	defer ts.Close()

	srvc := service.Service{Name: "mysql", Endpoint: map[string]string{"production": ts.URL}, Password: "secret", OwnerTeams: []string{s.team.Name}}
	err = service.Create(context.TODO(), srvc)
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
		Teams:       []string{s.team.Name},
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, instance.Name, job.Name)
	request, err := http.NewRequest("PUT", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusOK)
	c.Check(recorder.Body.String(), check.Equals, "")

	err = serviceInstancesCollection.FindOne(context.TODO(), mongoBSON.M{"name": instance.Name}).Decode(&instance)
	c.Assert(err, check.IsNil)
	c.Assert(instance.Jobs, check.DeepEquals, []string{job.Name})
	c.Assert(eventtest.EventDesc{
		Target: jobTarget(job.Name),
		Owner:  s.token.GetUserName(),
		Kind:   "job.update",
	}, eventtest.HasEvent)
}

func (s *S) TestJobServiceInstanceBindWithNonExistentServiceInstance(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
		Teams:       []string{s.team.Name},
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, "fake-mysql", job.Name)
	request, err := http.NewRequest("PUT", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusNotFound)
	c.Check(recorder.Body.String(), check.Equals, "service instance not found\n")
}

func (s *S) TestJobServiceInstanceBindServiceInstanceUpdateUnauthorized(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
		TeamOwner:   s.team.Name,
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, instance.Name, job.Name)
	request, err := http.NewRequest("PUT", url, nil)
	c.Assert(err, check.IsNil)

	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermJobUpdate,
		Context: permission.Context(permTypes.CtxTeam, s.team.Name),
	}, permTypes.Permission{
		Scheme:  permission.PermServiceInstanceUpdateBind,
		Context: permission.Context(permTypes.CtxServiceInstance, "invalid-team"),
	})
	request.Header.Set("Authorization", "bearer "+token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusForbidden)
	c.Check(recorder.Body.String(), check.Equals, "You don't have permission to do this action\n")
}

func (s *S) TestJobServiceInstanceBindWithNonExistentJob(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)

	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, instance.Name, "fake-job-name")
	request, err := http.NewRequest("PUT", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusNotFound)
	c.Check(recorder.Body.String(), check.Equals, "Job fake-job-name not found.\n")
}

func (s *S) TestJobServiceInstanceBindJobUpdateUnauthorized(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, instance.Name, job.Name)
	request, err := http.NewRequest("PUT", url, nil)
	c.Assert(err, check.IsNil)

	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermServiceInstanceUpdateBind,
		Context: permission.Context(permTypes.CtxTeam, s.team.Name),
	}, permTypes.Permission{
		Scheme:  permission.PermJobUpdate,
		Context: permission.Context(permTypes.CtxTeam, "invalid-team"),
	})
	request.Header.Set("Authorization", "bearer "+token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusForbidden)
	c.Check(recorder.Body.String(), check.Equals, "You don't have permission to do this action\n")
}

func (s *S) TestJobServiceInstanceBindWithInvalidPoolService(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	s.mockService.Pool.OnServices = func(pool string) ([]string, error) {
		return []string{}, nil
	}

	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, instance.Name, job.Name)
	request, err := http.NewRequest("PUT", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusBadRequest)
	c.Check(recorder.Body.String(), check.Equals, "service \"mysql\" is not available for pool \"pool1\".\n")
}

func (s *S) TestJobServiceInstanceBindFailedToBindServiceInstanceToJob(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	srvc := service.Service{Name: "mysql", Endpoint: map[string]string{"production": ts.URL}, Password: "secret", OwnerTeams: []string{s.team.Name}}
	err = service.Create(context.TODO(), srvc)
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
		Teams:       []string{s.team.Name},
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, instance.Name, job.Name)
	request, err := http.NewRequest("PUT", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusInternalServerError)
	c.Check(recorder.Body.String(), check.Equals, "Failed to bind the instance \"mysql/my-mysql\" to the job \"test-job\": invalid response:  (code: 500) (\"my-mysql\" is down)\n")
}

func (s *S) TestSuccessfulJobServiceInstanceUnbind(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	var called int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" && r.URL.Path == "/resources/my-mysql/binds/jobs/test-job" {
			atomic.StoreInt32(&called, 1)
		}
	}))
	defer ts.Close()

	srvc := service.Service{Name: "mysql", Endpoint: map[string]string{"production": ts.URL}, Password: "secret", OwnerTeams: []string{s.team.Name}}
	err = service.Create(context.TODO(), srvc)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			ServiceEnvs: []bindTypes.ServiceEnvVar{
				{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "localhost"}, InstanceName: "my-mysql", ServiceName: "mysql"},
				{EnvVar: bindTypes.EnvVar{Name: "DATABASE_PORT", Value: "3306"}, InstanceName: "my-mysql", ServiceName: "mysql"},
				{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "fakehost"}, InstanceName: "our-mysql", ServiceName: "mysql"},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
		Teams:       []string{s.team.Name},
		Jobs:        []string{job.Name},
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, instance.Name, job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)

	err = serviceInstancesCollection.FindOne(context.TODO(), mongoBSON.M{"name": instance.Name}).Decode(&instance)
	c.Assert(err, check.IsNil)
	c.Assert(instance.Jobs, check.DeepEquals, []string{})

	createdJob, err := servicemanager.Job.GetByName(context.TODO(), job.Name)
	c.Assert(err, check.IsNil)
	c.Assert(createdJob.Spec.ServiceEnvs, check.DeepEquals, []bindTypes.ServiceEnvVar{
		{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "fakehost"}, InstanceName: "our-mysql", ServiceName: "mysql"},
	})

	ch := make(chan bool)
	go func() {
		t := time.Tick(1)
		for <-t; atomic.LoadInt32(&called) == 0; <-t {
		}
		ch <- true
	}()
	select {
	case <-ch:
		c.Succeed()
	case <-time.After(1e9):
		c.Error("Failed to call API after 1 second.")
	}

	parts := strings.Split(recorder.Body.String(), "\n")
	c.Assert(parts, check.HasLen, 3)
	c.Assert(parts[0], check.Matches, `{"Message":".*---- Unsetting 2 environment variables ----\\n","Timestamp":".*"}`)
	c.Assert(parts[1], check.Matches, `{"Message":".*\\n.*Instance \\"my-mysql\\" is not bound to the job \\"test-job\\" anymore.\\n","Timestamp":".*"}`)
	c.Assert(parts[2], check.Equals, "")
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/x-json-stream")
	c.Assert(eventtest.EventDesc{
		Target: jobTarget(job.Name),
		Owner:  s.token.GetUserName(),
		Kind:   "job.update",
		StartCustomData: []map[string]any{
			{"name": ":job", "value": job.Name},
			{"name": ":instance", "value": instance.Name},
			{"name": ":service", "value": instance.ServiceName},
		},
	}, eventtest.HasEvent)
}

func (s *S) TestSuccessfulForceJobServiceInstanceUnbind(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" && r.URL.Path == "/resources/my-mysql/binds/jobs/test-job" {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("unbind error"))
		}
	}))
	defer ts.Close()

	srvc := service.Service{Name: "mysql", Endpoint: map[string]string{"production": ts.URL}, Password: "abcde", OwnerTeams: []string{s.team.Name}}
	err = service.Create(context.TODO(), srvc)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			ServiceEnvs: []bindTypes.ServiceEnvVar{
				{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "localhost"}, InstanceName: "my-mysql", ServiceName: "mysql"},
				{EnvVar: bindTypes.EnvVar{Name: "DATABASE_PORT", Value: "3306"}, InstanceName: "my-mysql", ServiceName: "mysql"},
				{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "fakehost"}, InstanceName: "our-mysql", ServiceName: "mysql"},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
		Teams:       []string{s.team.Name},
		Jobs:        []string{"test-job"},
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s?force=true", instance.ServiceName, instance.Name, job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)

	err = serviceInstancesCollection.FindOne(context.TODO(), mongoBSON.M{"name": instance.Name}).Decode(&instance)
	c.Assert(err, check.IsNil)
	c.Assert(instance.Jobs, check.DeepEquals, []string{})

	createdJob, err := servicemanager.Job.GetByName(context.TODO(), job.Name)
	c.Assert(err, check.IsNil)
	c.Assert(createdJob.Spec.ServiceEnvs, check.DeepEquals, []bindTypes.ServiceEnvVar{
		{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "fakehost"}, InstanceName: "our-mysql", ServiceName: "mysql"},
	})

	parts := strings.Split(recorder.Body.String(), "\n")
	c.Assert(parts, check.HasLen, 4)
	c.Assert(parts[0], check.Matches, `{"Message":".*\[unbind-job-endpoint\] ignored error due to force: Failed to unbind \(\\"/resources/my-mysql/binds/jobs/test-job\\"\): invalid response: unbind error \(code: 500\)\\n","Timestamp":".*"}`)
	c.Assert(parts[1], check.Matches, `{"Message":".*---- Unsetting 2 environment variables ----\\n","Timestamp":".*"}`)
	c.Assert(parts[2], check.Matches, `{"Message":".*\\n.*Instance \\"my-mysql\\" is not bound to the job \\"test-job\\" anymore.\\n","Timestamp":".*"}`)
	c.Assert(parts[3], check.Equals, "")
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/x-json-stream")
	c.Assert(eventtest.EventDesc{
		Target: jobTarget(job.Name),
		Owner:  s.token.GetUserName(),
		Kind:   "job.update",
		StartCustomData: []map[string]any{
			{"name": ":job", "value": job.Name},
			{"name": ":instance", "value": instance.Name},
			{"name": ":service", "value": instance.ServiceName},
			{"name": "force", "value": "true"},
		},
	}, eventtest.HasEvent)
}

func (s *S) TestJobServiceInstanceUnbindWithSameInstanceName(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" && r.URL.Path == "/resources/my-mysql/binds/jobs/test-job" {
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ts.Close()

	srvcs := []service.Service{
		{Name: "mysql", Endpoint: map[string]string{"production": ts.URL}, Password: "secret", OwnerTeams: []string{s.team.Name}},
		{Name: "mysql2", Endpoint: map[string]string{"production": ts.URL}, Password: "secret", OwnerTeams: []string{s.team.Name}},
	}
	for _, srvc := range srvcs {
		err = service.Create(context.TODO(), srvc)
		c.Assert(err, check.IsNil)
	}

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			ServiceEnvs: []bindTypes.ServiceEnvVar{
				{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "localhost"}, InstanceName: "my-mysql", ServiceName: "mysql"},
				{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "fakehost"}, InstanceName: "my-mysql", ServiceName: "mysql2"},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	instances := []service.ServiceInstance{
		{
			Name:        "my-mysql",
			ServiceName: "mysql",
			Teams:       []string{s.team.Name},
			Jobs:        []string{job.Name},
		},
		{
			Name:        "my-mysql",
			ServiceName: "mysql2",
			Teams:       []string{s.team.Name},
			Jobs:        []string{job.Name},
		},
	}

	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)

	for _, instance := range instances {
		_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
		c.Assert(err, check.IsNil)
	}

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instances[0].ServiceName, instances[0].Name, job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)

	var result service.ServiceInstance
	err = serviceInstancesCollection.FindOne(context.TODO(), mongoBSON.M{"name": instances[0].Name, "service_name": instances[0].ServiceName}).Decode(&result)
	c.Assert(err, check.IsNil)
	c.Assert(result.Jobs, check.DeepEquals, []string{})

	err = serviceInstancesCollection.FindOne(context.TODO(), mongoBSON.M{"name": instances[1].Name, "service_name": instances[1].ServiceName}).Decode(&result)
	c.Assert(err, check.IsNil)
	c.Assert(result.Jobs, check.DeepEquals, []string{job.Name})
}

func (s *S) TestJobServiceInstanceUnbindWithNonExistentJob(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
	}

	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)

	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, instance.Name, "fake-job-name")
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusNotFound)
	c.Check(recorder.Body.String(), check.Equals, "Job fake-job-name not found.\n")
}

func (s *S) TestJobServiceInstanceUnbindWithNonExistentServiceInstance(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
		Teams:       []string{s.team.Name},
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, "fake-mysql", job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusNotFound)
	c.Check(recorder.Body.String(), check.Equals, "service instance not found\n")
}

func (s *S) TestJobServiceInstanceUnbindServiceInstanceUpdateUnauthorized(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
		TeamOwner:   s.team.Name,
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, instance.Name, job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermJobUpdate,
		Context: permission.Context(permTypes.CtxTeam, s.team.Name),
	}, permTypes.Permission{
		Scheme:  permission.PermServiceInstanceUpdateBind,
		Context: permission.Context(permTypes.CtxServiceInstance, "invalid-team"),
	})
	request.Header.Set("Authorization", "bearer "+token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusForbidden)
	c.Check(recorder.Body.String(), check.Equals, "You don't have permission to do this action\n")
}

func (s *S) TestJobServiceInstanceUnbindJobUpdateUnauthorized(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, instance.Name, job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermServiceInstanceUpdateBind,
		Context: permission.Context(permTypes.CtxTeam, s.team.Name),
	}, permTypes.Permission{
		Scheme:  permission.PermJobUpdate,
		Context: permission.Context(permTypes.CtxTeam, "invalid-team"),
	})
	request.Header.Set("Authorization", "bearer "+token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusForbidden)
	c.Check(recorder.Body.String(), check.Equals, "You don't have permission to do this action\n")
}

func (s *S) TestSuccessfulForceJobServiceInstanceUnbindUnauthorized(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" && r.URL.Path == "/resources/my-mysql/binds/jobs/test-job" {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("unbind error"))
		}
	}))
	defer ts.Close()

	srvc := service.Service{Name: "mysql", Endpoint: map[string]string{"production": "fake-endpoint"}, Password: "secret", OwnerTeams: []string{s.team.Name}}
	err = service.Create(context.TODO(), srvc)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
		Teams:       []string{s.team.Name},
		Jobs:        []string{job.Name},
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s?force=true", instance.ServiceName, instance.Name, job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermServiceInstanceUpdateUnbind,
		Context: permission.Context(permTypes.CtxTeam, s.team.Name),
	}, permTypes.Permission{
		Scheme:  permission.PermJobUpdate,
		Context: permission.Context(permTypes.CtxTeam, s.team.Name),
	})

	request.Header.Set("Authorization", "bearer "+token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusForbidden)
	c.Assert(recorder.Body.String(), check.Equals, "You don't have permission to do this action\n")
}

func (s *S) TestJobServiceInstanceUnbindFailedToUnbindServiceInstanceFromJob(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	srvc := service.Service{Name: "mysql", Endpoint: map[string]string{"production": ts.URL}, Password: "secret", OwnerTeams: []string{s.team.Name}}
	err = service.Create(context.TODO(), srvc)
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	instance := service.ServiceInstance{
		Name:        "my-mysql",
		ServiceName: "mysql",
		Teams:       []string{s.team.Name},
		Jobs:        []string{job.Name},
	}
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertOne(context.TODO(), instance)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/services/%s/instances/%s/jobs/%s", instance.ServiceName, instance.Name, job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Check(recorder.Code, check.Equals, http.StatusInternalServerError)
	c.Check(recorder.Body.String(), check.Equals, "Failed to unbind (\"/resources/my-mysql/binds/jobs/test-job\"): invalid response:  (code: 500)\n")
}

func (s *S) TestGetEnvsAllJobEnvs(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Envs: []bindTypes.EnvVar{
				{Name: "MY_ENV", Value: "my-value", Public: true},
				{Name: "YOUR_ENV", Value: "your-value", Public: true},
				{Name: "THEIR_ENV", Value: "their-value", Public: true},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/jobs/%s/env", job.Name)
	request, err := http.NewRequest("GET", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)

	expected := []bindTypes.EnvVar{
		{Name: "MY_ENV", Value: "my-value", Public: true},
		{Name: "YOUR_ENV", Value: "your-value", Public: true},
		{Name: "THEIR_ENV", Value: "their-value", Public: true},
		{Name: "TSURU_SERVICES", Value: "{}", Public: false},
	}
	result := []bindTypes.EnvVar{}
	err = json.Unmarshal(recorder.Body.Bytes(), &result)
	c.Assert(err, check.IsNil)
	c.Assert(len(result), check.Equals, len(expected))

	for _, r := range result {
		for _, e := range expected {
			if e.Name == r.Name {
				c.Check(e.Public, check.Equals, r.Public)
				c.Check(e.Value, check.Equals, r.Value)
			}
		}
	}
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/json")
}

// changeAfterFirstLoadJobService runs change one time, after the first load of
// a job. So the copy of that load is out of date when the caller uses it.
type changeAfterFirstLoadJobService struct {
	jobTypes.JobService
	change func()
}

func (s *changeAfterFirstLoadJobService) GetByName(ctx context.Context, name string) (*jobTypes.Job, error) {
	j, err := s.JobService.GetByName(ctx, name)
	if change := s.change; change != nil {
		s.change = nil
		change()
	}
	return j, err
}

// serveWhileJobChanges sends the request to a job, and runs change on the
// current job between the first load of the handler and its event, with
// secrets:prune-mongodb. The job is bound to the instance my-mysql of the
// service mysql, and the instance other-mysql is free.
func (s *S) serveWhileJobChanges(c *check.C, method, url, contentType, body string, change func(*jobTypes.Job) error) {
	ctx := context.TODO()
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(ctx, pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"DATABASE_USER":"root"}`))
		}
	}))
	defer ts.Close()
	err = service.Create(ctx, service.Service{Name: "mysql", Endpoint: map[string]string{"production": ts.URL}, Password: "secret", OwnerTeams: []string{s.team.Name}})
	c.Assert(err, check.IsNil)

	s.mockService.Secret.Disabled = false
	config.Set("secrets:prune-mongodb", true)
	defer config.Unset("secrets:prune-mongodb")
	j := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			ServiceEnvs: []bindTypes.ServiceEnvVar{
				{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "localhost"}, InstanceName: "my-mysql", ServiceName: "mysql"},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{Kind: provTypes.DeployImage, Image: "busybox:1.28"},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(ctx, &j, user)
	c.Assert(err, check.IsNil)
	serviceInstancesCollection, err := storagev2.ServiceInstancesCollection()
	c.Assert(err, check.IsNil)
	_, err = serviceInstancesCollection.InsertMany(ctx, []any{
		service.ServiceInstance{Name: "my-mysql", ServiceName: "mysql", Teams: []string{s.team.Name}, Jobs: []string{j.Name}},
		service.ServiceInstance{Name: "other-mysql", ServiceName: "mysql", Teams: []string{s.team.Name}},
	})
	c.Assert(err, check.IsNil)

	jobService := servicemanager.Job
	defer func() { servicemanager.Job = jobService }()
	servicemanager.Job = &changeAfterFirstLoadJobService{JobService: jobService, change: func() {
		current, getErr := jobService.GetByName(ctx, j.Name)
		c.Assert(getErr, check.IsNil)
		c.Assert(change(current), check.IsNil)
	}}

	request, err := http.NewRequest(method, url, strings.NewReader(body))
	c.Assert(err, check.IsNil)
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code < http.StatusBadRequest, check.Equals, true, check.Commentf("status %d: %s", recorder.Code, recorder.Body.String()))
}

// serveWhileJobMigrates sends the request to a job that an env write migrates
// between the first load of the handler and its event. The handler must not
// save its old copy over the migrated job.
func (s *S) serveWhileJobMigrates(c *check.C, method, url, contentType, body string) {
	ctx := context.TODO()
	s.serveWhileJobChanges(c, method, url, contentType, body, func(current *jobTypes.Job) error {
		return job.SetEnvs(ctx, current, bindTypes.SetEnvArgs{Envs: []bindTypes.EnvVar{{Name: "PRIV", Value: "s3cret"}}})
	})

	// the job is still migrated, and it still has the variable of the env write
	got, err := servicemanager.Job.GetByName(ctx, "test-job")
	c.Assert(err, check.IsNil)
	c.Assert(got.SecretStorage, check.DeepEquals, &secret.Marker{Pruned: true})
	resolved, err := provision.ResolveJobSecrets(ctx, got)
	c.Assert(err, check.IsNil)
	envs := map[string]string{}
	for _, e := range resolved.Spec.Envs {
		envs[e.Name] = e.Value
	}
	c.Assert(envs["PRIV"], check.Equals, "s3cret")
}

const formContentType = "application/x-www-form-urlencoded"

func (s *S) TestSetJobEnvKeepsJobThatMigratedAfterTheFirstLoad(c *check.C) {
	v, err := form.EncodeToValues(&apiTypes.Envs{Envs: []apiTypes.Env{{Name: "OTHER", Value: "1"}}})
	c.Assert(err, check.IsNil)
	s.serveWhileJobMigrates(c, "POST", "/jobs/test-job/env", formContentType, v.Encode())
}

func (s *S) TestUnsetJobEnvKeepsJobThatMigratedAfterTheFirstLoad(c *check.C) {
	s.serveWhileJobMigrates(c, "DELETE", "/jobs/test-job/env?env=OTHER", formContentType, "")
}

func (s *S) TestUpdateJobKeepsJobThatMigratedAfterTheFirstLoad(c *check.C) {
	s.serveWhileJobMigrates(c, "PUT", "/jobs/test-job", "application/json", `{"name":"test-job","description":"new description"}`)
}

func (s *S) TestBindJobKeepsJobThatMigratedAfterTheFirstLoad(c *check.C) {
	s.serveWhileJobMigrates(c, "PUT", "/services/mysql/instances/other-mysql/jobs/test-job", formContentType, "")
}

func (s *S) TestDeleteJobDeletesSecretPathOfBindAddedAfterTheFirstLoad(c *check.C) {
	ctx := context.TODO()
	const bindPath = "jobs/test-job/services/mysql/other-mysql"
	s.serveWhileJobChanges(c, "DELETE", "/jobs/test-job", formContentType, "", func(current *jobTypes.Job) error {
		err := servicemanager.Job.AddServiceEnv(ctx, current, jobTypes.AddInstanceArgs{Envs: []bindTypes.ServiceEnvVar{
			{EnvVar: bindTypes.EnvVar{Name: "DATABASE_USER", Value: "root"}, ServiceName: "mysql", InstanceName: "other-mysql"},
		}})
		c.Assert(err, check.IsNil)
		values, err := s.mockService.Secret.Get(ctx, bindPath)
		c.Assert(err, check.IsNil)
		c.Assert(values, check.DeepEquals, secret.Values{"DATABASE_USER": "root"})
		return nil
	})

	_, err := servicemanager.Job.GetByName(ctx, "test-job")
	c.Assert(err, check.Equals, jobTypes.ErrJobNotFound)
	// the first copy of the handler did not have this bind
	for _, path := range []string{"jobs/test-job", "jobs/test-job/services/mysql/my-mysql", bindPath} {
		values, err := s.mockService.Secret.Get(ctx, path)
		c.Assert(err, check.IsNil)
		c.Assert(values, check.HasLen, 0, check.Commentf(path))
	}
}

func (s *S) TestUnbindJobKeepsJobThatMigratedAfterTheFirstLoad(c *check.C) {
	s.serveWhileJobMigrates(c, "DELETE", "/services/mysql/instances/my-mysql/jobs/test-job", formContentType, "")
}

func (s *S) TestGetJobEnvFromSecretStorage(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	s.mockService.Secret.Disabled = false
	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Envs:     []bindTypes.EnvVar{{Name: "DATABASE_PASSWORD"}},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
		SecretStorage: &secret.Marker{Backend: "vault", Pruned: true},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)
	err = s.mockService.Secret.Put(context.TODO(), "jobs/test-job", secret.Values{"DATABASE_PASSWORD": "s3cret"})
	c.Assert(err, check.IsNil)

	for _, url := range []string{"/jobs/test-job/env?env=DATABASE_PASSWORD", "/jobs/test-job/env"} {
		request, err := http.NewRequest("GET", url, nil)
		c.Assert(err, check.IsNil)
		request.Header.Set("Authorization", "b "+s.token.GetValue())
		recorder := httptest.NewRecorder()
		s.testServer.ServeHTTP(recorder, request)
		c.Assert(recorder.Code, check.Equals, http.StatusOK)
		var result []bindTypes.EnvVar
		err = json.Unmarshal(recorder.Body.Bytes(), &result)
		c.Assert(err, check.IsNil)
		var got string
		for _, e := range result {
			if e.Name == "DATABASE_PASSWORD" {
				got = e.Value
			}
		}
		c.Assert(got, check.Equals, "s3cret")
	}
}

func (s *S) TestGetOneJobEnv(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Envs: []bindTypes.EnvVar{
				{Name: "MY_ENV", Value: "my-value", Public: true},
				{Name: "YOUR_ENV", Value: "your-value", Public: true},
				{Name: "THEIR_ENV", Value: "their-value", Public: true},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/jobs/%s/env?env=MY_ENV", job.Name)
	request, err := http.NewRequest("GET", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)

	expected := []map[string]any{{
		"name":   "MY_ENV",
		"value":  "my-value",
		"public": true,
		"alias":  "",
	}}
	result := []map[string]any{}
	err = json.Unmarshal(recorder.Body.Bytes(), &result)
	c.Assert(err, check.IsNil)
	c.Assert(result, check.DeepEquals, expected)
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/json")
}

func (s *S) TestGetMultipleJobEnvs(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Envs: []bindTypes.EnvVar{
				{Name: "MY_ENV", Value: "my-value", Public: true},
				{Name: "YOUR_ENV", Value: "your-value", Public: true},
				{Name: "THEIR_ENV", Value: "their-value", Public: true},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/jobs/%s/env?env=MY_ENV&env=THEIR_ENV", job.Name)
	request, err := http.NewRequest("GET", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	c.Assert(recorder.Header().Get("Content-type"), check.Equals, "application/json")

	expected := []map[string]any{
		{"name": "MY_ENV", "value": "my-value", "public": true, "alias": ""},
		{"name": "THEIR_ENV", "value": "their-value", "public": true, "alias": ""},
	}
	var got []map[string]any
	err = json.Unmarshal(recorder.Body.Bytes(), &got)
	c.Assert(err, check.IsNil)
	c.Assert(got, check.DeepEquals, expected)
}

func (s *S) TestGetEnvJobDoesNotExist(c *check.C) {
	request, err := http.NewRequest("GET", "/jobs/unknown/env", nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusNotFound)
	c.Assert(recorder.Body.String(), check.Equals, "Job unknown not found.\n")
}

func (s *S) TestGetJobEnvUserDoesNotHaveAccessToTheJob(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Envs: []bindTypes.EnvVar{
				{Name: "MY_ENV", Value: "my-value", Public: true},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermJobRead,
		Context: permission.Context(permTypes.CtxJob, "-invalid-"),
	})
	url := fmt.Sprintf("/jobs/%s/env?envs=MY_ENV", job.Name)
	request, err := http.NewRequest("GET", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusForbidden)
}

func (s *S) TestJobEnvPublicEnvironmentVariableInTheJob(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")
	j := &jobTypes.Job{Name: "black-dog",
		TeamOwner: s.team.Name, Pool: "pool1",
		Spec: jobTypes.JobSpec{Schedule: "* * * * *"},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), j, user)
	c.Assert(err, check.IsNil)
	url := fmt.Sprintf("/jobs/%s/env", j.Name)
	d := apiTypes.Envs{
		Envs: []apiTypes.Env{
			{Name: "DATABASE_HOST", Value: "localhost", Alias: ""},
		},
		NoRestart: false,
		Private:   false,
	}
	v, err := form.EncodeToValues(&d)
	c.Assert(err, check.IsNil)
	b := strings.NewReader(v.Encode())
	request, err := http.NewRequest("POST", url, b)
	c.Assert(err, check.IsNil)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/x-json-stream")
	j, err = servicemanager.Job.GetByName(context.TODO(), "black-dog")
	c.Assert(err, check.IsNil)
	expected := bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "localhost", Public: true}
	c.Assert(j.Spec.Envs[0], check.DeepEquals, expected)
	c.Assert(recorder.Body.String(), check.Matches,
		`{"Message":".*---- Setting 1 new environment variables ----\\n","Timestamp":".*"}
`)
	c.Assert(eventtest.EventDesc{
		Target: jobTarget(j.Name),
		Owner:  s.token.GetUserName(),
		Kind:   "job.update",
		StartCustomData: []map[string]any{
			{"name": ":name", "value": j.Name},
			{"name": "Envs.0.Name", "value": "DATABASE_HOST"},
			{"name": "Envs.0.Value", "value": "localhost"},
			{"name": "NoRestart", "value": ""},
			{"name": "Private", "value": ""},
		},
	}, eventtest.HasEvent)
}

func (s *S) TestSetJobEnvPrivateEnvironmentVariableInTheJob(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	job := jobTypes.Job{
		Name:      "test-job",
		TeamOwner: s.team.Name,
		Pool:      "pool1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/jobs/%s/env", job.Name)
	d := apiTypes.Envs{
		Envs: []apiTypes.Env{
			{Name: "DATABASE_PASSWORD", Value: "secret", Alias: ""},
		},
		NoRestart: false,
		Private:   true,
	}

	v, err := form.EncodeToValues(&d)
	c.Assert(err, check.IsNil)

	buffer := strings.NewReader(v.Encode())
	request, err := http.NewRequest("POST", url, buffer)
	c.Assert(err, check.IsNil)

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/x-json-stream")

	createdJob, err := servicemanager.Job.GetByName(context.TODO(), job.Name)
	c.Assert(err, check.IsNil)
	c.Assert(createdJob.Spec.Envs[0], check.DeepEquals, bindTypes.EnvVar{
		Name: "DATABASE_PASSWORD", Value: "secret", Public: false,
	})
	c.Assert(recorder.Body.String(), check.Matches,
		`{"Message":".*---- Setting 1 new environment variables ----\\n","Timestamp":".*"}\n`,
	)
	c.Assert(eventtest.EventDesc{
		Target: jobTarget(job.Name),
		Owner:  s.token.GetUserName(),
		Kind:   "job.update",
		StartCustomData: []map[string]any{
			{"name": ":name", "value": job.Name},
			{"name": "Envs.0.Name", "value": "DATABASE_PASSWORD"},
			{"name": "Envs.0.Value", "value": "*****"},
			{"name": "Private", "value": "true"},
		},
	}, eventtest.HasEvent)
}

func (s *S) TestSetJobEnvSetMultipleEnvironmentVariablesInTheJob(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	job := jobTypes.Job{
		Name:      "test-job",
		TeamOwner: s.team.Name,
		Pool:      "pool1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/jobs/%s/env", job.Name)
	d := apiTypes.Envs{
		Envs: []apiTypes.Env{
			{Name: "DATABASE_HOST", Value: "localhost", Alias: ""},
			{Name: "DATABASE_USER", Value: "root", Alias: ""},
		},
		NoRestart: false,
		Private:   false,
	}
	v, err := form.EncodeToValues(&d)
	c.Assert(err, check.IsNil)

	buffer := strings.NewReader(v.Encode())
	request, err := http.NewRequest("POST", url, buffer)
	c.Assert(err, check.IsNil)

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/x-json-stream")

	createdJob, err := servicemanager.Job.GetByName(context.TODO(), job.Name)
	c.Assert(err, check.IsNil)
	c.Assert(createdJob.Spec.Envs, check.DeepEquals, []bindTypes.EnvVar{
		{Name: "DATABASE_HOST", Value: "localhost", Public: true},
		{Name: "DATABASE_USER", Value: "root", Public: true},
	})
	c.Assert(eventtest.EventDesc{
		Target: jobTarget(job.Name),
		Owner:  s.token.GetUserName(),
		Kind:   "job.update",
		StartCustomData: []map[string]any{
			{"name": ":name", "value": job.Name},
			{"name": "Envs.0.Name", "value": "DATABASE_HOST"},
			{"name": "Envs.0.Value", "value": "localhost"},
			{"name": "Envs.1.Name", "value": "DATABASE_USER"},
			{"name": "Envs.1.Value", "value": "root"},
			{"name": "NoRestart", "value": ""},
			{"name": "Private", "value": ""},
		},
	}, eventtest.HasEvent)
}

func (s *S) TestSetJobEnvNotToChangeValueOfServiceVariables(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	job := jobTypes.Job{
		Name:      "test-job",
		TeamOwner: s.team.Name,
		Pool:      "pool1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Envs: []bindTypes.EnvVar{
				{Name: "DATABASE_HOST", Value: "envhost", Public: true},
			},
			ServiceEnvs: []bindTypes.ServiceEnvVar{
				{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "servicehost"}, InstanceName: "myinstance", ServiceName: "srv1"},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/jobs/%s/env", job.Name)
	d := apiTypes.Envs{
		Envs: []apiTypes.Env{
			{Name: "DATABASE_HOST", Value: "newhost", Alias: ""},
		},
		NoRestart: false,
		Private:   false,
	}
	v, err := form.EncodeToValues(&d)
	c.Assert(err, check.IsNil)

	buffer := strings.NewReader(v.Encode())
	request, err := http.NewRequest("POST", url, buffer)
	c.Assert(err, check.IsNil)

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/x-json-stream")

	createdJob, err := servicemanager.Job.GetByName(context.TODO(), job.Name)
	c.Assert(err, check.IsNil)
	c.Assert(createdJob.Spec.ServiceEnvs, check.DeepEquals, []bindTypes.ServiceEnvVar{
		{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "servicehost"}, InstanceName: "myinstance", ServiceName: "srv1"},
	})
	c.Assert(createdJob.Spec.Envs, check.DeepEquals, []bindTypes.EnvVar{
		{Name: "DATABASE_HOST", Value: "newhost", Public: true},
	})
	c.Assert(eventtest.EventDesc{
		Target: jobTarget(job.Name),
		Owner:  s.token.GetUserName(),
		Kind:   "job.update",
		StartCustomData: []map[string]any{
			{"name": ":name", "value": job.Name},
			{"name": "Envs.0.Name", "value": "DATABASE_HOST"},
			{"name": "Envs.0.Value", "value": "newhost"},
			{"name": "Private", "value": ""},
		},
	}, eventtest.HasEvent)
}

func (s *S) TestSetBindEnvMissingFormBody(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	job := jobTypes.Job{
		Name:      "test-job",
		TeamOwner: s.team.Name,
		Pool:      "pool1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/jobs/%s/env", job.Name)
	request, err := http.NewRequest("POST", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusBadRequest)
	c.Assert(recorder.Body.String(), check.Matches, ".*missing form body\n")
}

func (s *S) TestSetJobEnvReturnsBadRequestIfVariablesAreMissing(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		TeamOwner: s.team.Name,
		Pool:      "pool1",
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}

	url := fmt.Sprintf("/jobs/%s/env", job.Name)
	request, err := http.NewRequest("POST", url, strings.NewReader(""))
	c.Assert(err, check.IsNil)

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusBadRequest)
	c.Assert(recorder.Body.String(), check.Equals, "You must provide the list of environment variables\n")
}

func (s *S) TestSetJobEnvReturnsNotFoundIfTheJobDoesNotExist(c *check.C) {
	d := apiTypes.Envs{
		Envs: []apiTypes.Env{
			{Name: "DATABASE_HOST", Value: "newhost", Alias: ""},
		},
		NoRestart: false,
		Private:   false,
	}
	v, err := form.EncodeToValues(&d)
	c.Assert(err, check.IsNil)

	buffer := strings.NewReader(v.Encode())
	request, err := http.NewRequest("POST", "/jobs/unknown/env", buffer)
	c.Assert(err, check.IsNil)

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusNotFound)
	c.Assert(recorder.Body.String(), check.Equals, "Job unknown not found.\n")
}

func (s *S) TestSetJobEnvReturnsForbiddenIfTheUserDoesNotHaveAccessToTheJob(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	job := jobTypes.Job{
		Name:      "test-job",
		TeamOwner: s.team.Name,
		Pool:      "pool1",
		Spec: jobTypes.JobSpec{
			Schedule: "@yearly",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermJobUpdate,
		Context: permission.Context(permTypes.CtxJob, "another-job"),
	})
	d := apiTypes.Envs{
		Envs: []apiTypes.Env{
			{Name: "DATABASE_HOST", Value: "localhost", Alias: ""},
		},
		NoRestart: false,
		Private:   false,
	}
	v, err := form.EncodeToValues(&d)
	c.Assert(err, check.IsNil)

	buffer := strings.NewReader(v.Encode())
	url := fmt.Sprintf("/jobs/%s/env", job.Name)
	request, err := http.NewRequest("POST", url, buffer)
	c.Assert(err, check.IsNil)

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Authorization", "bearer "+token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusForbidden)
}

func (s *S) TestSetJobEnvReturnsBadRequestWhenGivenInvalidEnvName(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	job := jobTypes.Job{
		Name:      "test-job",
		TeamOwner: s.team.Name,
		Pool:      "pool1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/jobs/%s/env", job.Name)
	d := apiTypes.Envs{
		Envs: []apiTypes.Env{
			{Name: "INVALID ENV", Value: "value"},
		},
	}
	v, err := form.EncodeToValues(&d)
	c.Assert(err, check.IsNil)

	buffer := strings.NewReader(v.Encode())
	request, err := http.NewRequest(http.MethodPost, url, buffer)
	c.Assert(err, check.IsNil)

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Authorization", "bearer "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusBadRequest)
}

func (s *S) TestUnsetJobEnv(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "tsuru/python:latest",
		},
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Envs: []bindTypes.EnvVar{
				{Name: "DATABASE_HOST", Value: "localhost", Public: true},
				{Name: "DATABASE_USER", Value: "admin", Public: true},
				{Name: "DATABASE_PASSWORD", Value: "secret", Public: false},
			},
		},
	}

	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/jobs/%s/env?env=DATABASE_HOST", job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/x-json-stream")

	createdJob, err := servicemanager.Job.GetByName(context.TODO(), job.Name)
	c.Assert(err, check.IsNil)
	c.Assert(createdJob.Spec.Envs, check.DeepEquals, []bindTypes.EnvVar{
		{Name: "DATABASE_PASSWORD", Value: "secret", Public: false},
		{Name: "DATABASE_USER", Value: "admin", Public: true},
	})

	c.Assert(recorder.Body.String(), check.Matches,
		`{"Message":".*---- Unsetting 1 environment variables ----\\n","Timestamp":".*"}\n`,
	)
	c.Assert(eventtest.EventDesc{
		Target: jobTarget(job.Name),
		Owner:  s.token.GetUserName(),
		Kind:   "job.update",
		StartCustomData: []map[string]any{
			{"name": ":name", "value": job.Name},
			{"name": "env", "value": "DATABASE_HOST"},
		},
	}, eventtest.HasEvent)
}

func (s *S) TestUnsetJobEnvRemovesMultipleEnvironmentVariables(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Envs: []bindTypes.EnvVar{
				{Name: "DATABASE_HOST", Value: "localhost", Public: true},
				{Name: "DATABASE_USER", Value: "admin", Public: true},
				{Name: "DATABASE_PASSWORD", Value: "secret", Public: false},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "tsuru/python:latest",
		},
	}

	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/jobs/%s/env?env=DATABASE_HOST&env=DATABASE_USER", job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/x-json-stream")

	createdJob, err := servicemanager.Job.GetByName(context.TODO(), job.Name)
	c.Assert(err, check.IsNil)
	c.Assert(createdJob.Spec.Envs, check.DeepEquals, []bindTypes.EnvVar{
		{Name: "DATABASE_PASSWORD", Value: "secret", Public: false},
	})

	c.Assert(recorder.Body.String(), check.Matches,
		`{"Message":".*---- Unsetting 2 environment variables ----\\n","Timestamp":".*"}\n`,
	)
	c.Assert(eventtest.EventDesc{
		Target: jobTarget(job.Name),
		Owner:  s.token.GetUserName(),
		Kind:   "job.update",
		StartCustomData: []map[string]any{
			{"name": ":name", "value": job.Name},
			{"name": "env", "value": []string{"DATABASE_HOST", "DATABASE_USER"}},
		},
	}, eventtest.HasEvent)
}

func (s *S) TestUnsetJobEnvRemovesPrivateVariables(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Envs: []bindTypes.EnvVar{
				{Name: "DATABASE_PASSWORD", Value: "secret", Public: false},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "tsuru/python:latest",
		},
	}

	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	url := fmt.Sprintf("/jobs/%s/env?env=DATABASE_PASSWORD", job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	c.Assert(recorder.Header().Get("Content-Type"), check.Equals, "application/x-json-stream")

	createdJob, err := servicemanager.Job.GetByName(context.TODO(), job.Name)
	c.Assert(err, check.IsNil)
	c.Assert(createdJob.Spec.Envs, check.DeepEquals, []bindTypes.EnvVar{})

	c.Assert(recorder.Body.String(), check.Matches,
		`{"Message":".*---- Unsetting 1 environment variables ----\\n","Timestamp":".*"}\n`,
	)
	c.Assert(eventtest.EventDesc{
		Target: jobTarget(job.Name),
		Owner:  s.token.GetUserName(),
		Kind:   "job.update",
		StartCustomData: []map[string]any{
			{"name": ":name", "value": job.Name},
			{"name": "env", "value": "DATABASE_PASSWORD"},
		},
	}, eventtest.HasEvent)
}

func (s *S) TestUnsetJobEnvReturnsBadRequestWhenVariablesMissing(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Envs: []bindTypes.EnvVar{
				{Name: "DATABASE_HOST", Value: "fakehost", Public: false},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "tsuru/python:latest",
		},
	}
	url := fmt.Sprintf("/jobs/%s/env?env=", job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusBadRequest)
	c.Assert(recorder.Body.String(), check.Equals, "You must provide the list of environment variables.\n")
}

func (s *S) TestUnsetJobEnvReturnsNotFoundWhenJobDoesNotExist(c *check.C) {
	request, err := http.NewRequest("DELETE", "/jobs/unknown/env?env=ble", nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusNotFound)
	c.Assert(recorder.Body.String(), check.Equals, "Job unknown not found.\n")
}

func (s *S) TestUnsetJobEnvReturnsForbiddenWhenUserDoesNotHaveAccessToTheJob(c *check.C) {
	err := pool.AddPool(context.TODO(), pool.AddPoolOptions{Name: "pool1", Default: false, Public: true})
	c.Assert(err, check.IsNil)

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	job := jobTypes.Job{
		Name:      "test-job",
		Pool:      "pool1",
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Envs: []bindTypes.EnvVar{
				{Name: "DATABASE_HOST", Value: "fakehost", Public: false},
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "tsuru/python:latest",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err = servicemanager.Job.CreateJob(context.TODO(), &job, user)
	c.Assert(err, check.IsNil)

	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermJobUpdate,
		Context: permission.Context(permTypes.CtxJob, "another-job"),
	})
	url := fmt.Sprintf("/jobs/%s/env?env=DATABASE_HOST", job.Name)
	request, err := http.NewRequest("DELETE", url, nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+token.GetValue())
	recorder := httptest.NewRecorder()
	c.Assert(err, check.IsNil)
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusForbidden)
}

func (s *S) TestJobLogShouldReturnNotFoundWhenJobDoesNotExist(c *check.C) {
	request, err := http.NewRequest("GET", "/jobs/unknown/log/?lines=10", nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusNotFound)
}

func (s *S) TestJobLogReturnsForbiddenIfTheGivenUserDoesNotHaveAccessToTheJob(c *check.C) {
	j := jobTypes.Job{Name: "lost", Pool: "test1"}

	jobsCollection, err := storagev2.JobsCollection()
	c.Assert(err, check.IsNil)

	_, err = jobsCollection.InsertOne(context.TODO(), j)
	c.Assert(err, check.IsNil)
	token := userWithPermission(c, permTypes.Permission{
		Scheme:  permission.PermJobRead,
		Context: permission.Context(permTypes.CtxTeam, "no-access"),
	})
	request, err := http.NewRequest("GET", fmt.Sprintf("/jobs/%s/log?lines=10", j.Name), nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusForbidden)
}

func (s *S) TestJobLogsList(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	j := jobTypes.Job{
		Name:      "lost1",
		Pool:      s.Pool,
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j, user)
	c.Assert(err, check.IsNil)
	request, err := http.NewRequest("GET", fmt.Sprintf("/jobs/%s/log?lines=10", j.Name), nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	var logs []appTypes.Applog
	err = json.Unmarshal(recorder.Body.Bytes(), &logs)
	c.Assert(err, check.IsNil)
	c.Assert(logs[0].Message, check.Equals, "Fake message from provisioner")
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
}

func (s *S) TestJobLogsWatch(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		prov := provisiontest.ProvisionerInstance
		prov.LogsEnabled = true
		return &provisiontest.JobProvisioner{FakeProvisioner: prov}, nil
	})
	defer provision.Unregister("jobProv")
	j := jobTypes.Job{
		Name:      "j1",
		Pool:      s.Pool,
		TeamOwner: s.team.Name,
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.18",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j, user)
	c.Assert(err, check.IsNil)
	logWatcher, err := s.provisioner.WatchLogs(context.TODO(), &logTypes.LogabbleObject{
		Name: j.Name,
		Pool: j.Pool,
	}, appTypes.ListLogArgs{
		Name: j.Name,
		Type: logTypes.LogTypeJob,
	})
	c.Assert(err, check.IsNil)
	c.Assert(<-logWatcher.Chan(), check.DeepEquals, appTypes.Applog{
		Message: "Fake message from provisioner",
	})
	enc := &fakeEncoder{done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		logWatcher.(*appTypes.MockLogWatcher).Enqueue(appTypes.Applog{Message: "xyz"})
		<-enc.done
		cancel()
	}()
	err = followLogs(ctx, j.Name, logWatcher, enc)
	c.Assert(err, check.IsNil)
	msgSlice, ok := enc.msg.([]appTypes.Applog)
	c.Assert(ok, check.Equals, true)
	c.Assert(msgSlice, check.DeepEquals, []appTypes.Applog{{Message: "xyz"}})
}

func (s *S) TestCreateJobWithTags(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner

	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	ij := inputJob{
		Name:      "job-with-tags",
		TeamOwner: s.team.Name,
		Plan:      "default-plan",
		Container: jobTypes.ContainerInfo{
			OriginalImageSrc: "busybox:1.28",
		},
		Schedule: "* * * * *",
		Pool:     "test1",
		Tags:     []string{"tag1", "tag2", "tag3"},
	}
	var buffer bytes.Buffer
	err := json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)

	request, err := http.NewRequest("POST", "/jobs", &buffer)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusCreated, check.Commentf("Response: %s", recorder.Body.String()))

	// Verify tags are stored in the database
	collection, err := storagev2.JobsCollection()
	c.Assert(err, check.IsNil)

	var gotJob jobTypes.Job
	err = collection.FindOne(context.TODO(), mongoBSON.M{"name": "job-with-tags"}).Decode(&gotJob)
	c.Assert(err, check.IsNil)
	c.Assert(gotJob.Tags, check.DeepEquals, []string{"tag1", "tag2", "tag3"})
}

func (s *S) TestCreateJobWithTagsAndTagValidator(c *check.C) {
	previousTagService := servicemanager.Tag
	defer func() {
		servicemanager.Tag = previousTagService
	}()
	servicemanager.Tag = &tagTypes.MockServiceTagServiceClient{
		OnValidate: func(in *tagTypes.TagValidationRequest) (*tagTypes.ValidationResponse, error) {
			c.Assert(in.Operation, check.Equals, tagTypes.OperationKind_OPERATION_KIND_CREATE)
			c.Assert(in.Tags, check.DeepEquals, []string{"invalid-tag"})
			return &tagTypes.ValidationResponse{Valid: false, Error: "invalid tag"}, nil
		},
	}

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	ij := inputJob{
		Name:      "job-with-invalid-tags",
		TeamOwner: s.team.Name,
		Plan:      "default-plan",
		Container: jobTypes.ContainerInfo{
			OriginalImageSrc: "busybox:1.28",
		},
		Schedule: "* * * * *",
		Pool:     "test1",
		Tags:     []string{"invalid-tag"},
	}
	var buffer bytes.Buffer
	err := json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)

	request, err := http.NewRequest("POST", "/jobs", &buffer)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusBadRequest)
	c.Assert(recorder.Body.String(), check.Equals, "invalid tag\n")
}

func (s *S) TestUpdateJobWithTags(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	// Create a job without tags
	j := jobTypes.Job{
		Name:      "job-to-update",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Container: jobTypes.ContainerInfo{
				OriginalImageSrc: "busybox:1.28",
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j, user)
	c.Assert(err, check.IsNil)

	// Update with tags
	ij := inputJob{
		Name:      "job-to-update",
		TeamOwner: j.TeamOwner,
		Pool:      "test1",
		Tags:      []string{"new-tag1", "new-tag2"},
	}
	var buffer bytes.Buffer
	err = json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)

	request, err := http.NewRequest("PUT", "/jobs/job-to-update", &buffer)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusAccepted)

	// Verify tags are updated in the database
	collection, err := storagev2.JobsCollection()
	c.Assert(err, check.IsNil)

	var gotJob jobTypes.Job
	err = collection.FindOne(context.TODO(), mongoBSON.M{"name": "job-to-update"}).Decode(&gotJob)
	c.Assert(err, check.IsNil)
	c.Assert(gotJob.Tags, check.DeepEquals, []string{"new-tag1", "new-tag2"})
}

func (s *S) TestUpdateJobWithTagsAndTagValidator(c *check.C) {
	previousTagService := servicemanager.Tag
	defer func() {
		servicemanager.Tag = previousTagService
	}()
	servicemanager.Tag = &tagTypes.MockServiceTagServiceClient{
		OnValidate: func(in *tagTypes.TagValidationRequest) (*tagTypes.ValidationResponse, error) {
			c.Assert(in.Operation, check.Equals, tagTypes.OperationKind_OPERATION_KIND_UPDATE)
			c.Assert(in.Tags, check.DeepEquals, []string{"invalid-tag"})
			return &tagTypes.ValidationResponse{Valid: false, Error: "invalid tag on update"}, nil
		},
	}

	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	// Create a job without tags
	j := jobTypes.Job{
		Name:      "job-to-update-invalid",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Container: jobTypes.ContainerInfo{
				OriginalImageSrc: "busybox:1.28",
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	user, _ := auth.ConvertOldUser(s.user, nil)
	err := servicemanager.Job.CreateJob(context.TODO(), &j, user)
	c.Assert(err, check.IsNil)

	// Update with invalid tags
	ij := inputJob{
		Name:      "job-to-update-invalid",
		TeamOwner: j.TeamOwner,
		Pool:      "test1",
		Tags:      []string{"invalid-tag"},
	}
	var buffer bytes.Buffer
	err = json.NewEncoder(&buffer).Encode(ij)
	c.Assert(err, check.IsNil)

	request, err := http.NewRequest("PUT", "/jobs/job-to-update-invalid", &buffer)
	c.Assert(err, check.IsNil)

	request.Header.Set("Authorization", "b "+s.token.GetValue())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusBadRequest)
	c.Assert(recorder.Body.String(), check.Equals, "invalid tag on update\n")
}

func (s *S) TestJobListFilteringByTags(c *check.C) {
	oldProvisioner := provision.DefaultProvisioner
	defer func() { provision.DefaultProvisioner = oldProvisioner }()
	provision.DefaultProvisioner = "jobProv"
	provision.Register("jobProv", func() (provision.Provisioner, error) {
		return &provisiontest.JobProvisioner{FakeProvisioner: provisiontest.ProvisionerInstance}, nil
	})
	defer provision.Unregister("jobProv")

	user, _ := auth.ConvertOldUser(s.user, nil)

	// Create job1 with tags
	j1 := jobTypes.Job{
		Name:      "job1",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Tags:      []string{"tag1", "tag2"},
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Container: jobTypes.ContainerInfo{
				OriginalImageSrc: "busybox:1.28",
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	err := servicemanager.Job.CreateJob(context.TODO(), &j1, user)
	c.Assert(err, check.IsNil)

	// Create job2 with different tags
	j2 := jobTypes.Job{
		Name:      "job2",
		TeamOwner: s.team.Name,
		Pool:      "test1",
		Tags:      []string{"tag2", "tag3"},
		Spec: jobTypes.JobSpec{
			Schedule: "* * * * *",
			Container: jobTypes.ContainerInfo{
				OriginalImageSrc: "busybox:1.28",
			},
		},
		DeployOptions: &jobTypes.DeployOptions{
			Kind:  provTypes.DeployImage,
			Image: "busybox:1.28",
		},
	}
	err = servicemanager.Job.CreateJob(context.TODO(), &j2, user)
	c.Assert(err, check.IsNil)

	// Test filtering by tag3 (should return only job2)
	request, err := http.NewRequest("GET", "/jobs?tag=tag3", nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder := httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	jobs := []jobTypes.Job{}
	err = json.Unmarshal(recorder.Body.Bytes(), &jobs)
	c.Assert(err, check.IsNil)
	c.Assert(jobs, check.HasLen, 1)
	c.Assert(jobs[0].Name, check.Equals, "job2")
	c.Assert(jobs[0].Tags, check.DeepEquals, []string{"tag2", "tag3"})

	// Test filtering by tag1 and tag2 (should return only job1)
	request, err = http.NewRequest("GET", "/jobs?tag=tag1&tag=tag2", nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder = httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	jobs = []jobTypes.Job{}
	err = json.Unmarshal(recorder.Body.Bytes(), &jobs)
	c.Assert(err, check.IsNil)
	c.Assert(jobs, check.HasLen, 1)
	c.Assert(jobs[0].Name, check.Equals, "job1")
	c.Assert(jobs[0].Tags, check.DeepEquals, []string{"tag1", "tag2"})

	// Test filtering by tag2 (should return job1 and job2)
	request, err = http.NewRequest("GET", "/jobs?tag=tag2", nil)
	c.Assert(err, check.IsNil)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "b "+s.token.GetValue())
	recorder = httptest.NewRecorder()
	s.testServer.ServeHTTP(recorder, request)
	c.Assert(recorder.Code, check.Equals, http.StatusOK)
	jobs = []jobTypes.Job{}
	err = json.Unmarshal(recorder.Body.Bytes(), &jobs)
	c.Assert(err, check.IsNil)
	c.Assert(jobs, check.HasLen, 2)
	c.Assert(jobs[0].Name, check.Equals, "job1")
	c.Assert(jobs[1].Name, check.Equals, "job2")
	c.Assert(jobs[0].Tags, check.DeepEquals, []string{"tag1", "tag2"})
	c.Assert(jobs[1].Tags, check.DeepEquals, []string{"tag2", "tag3"})
}
