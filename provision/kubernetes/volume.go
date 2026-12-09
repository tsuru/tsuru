// Copyright 2017 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package kubernetes

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/pkg/errors"
	"github.com/tsuru/tsuru/provision"
	"github.com/tsuru/tsuru/servicemanager"
	"github.com/tsuru/tsuru/set"
	appTypes "github.com/tsuru/tsuru/types/app"
	volumeTypes "github.com/tsuru/tsuru/types/volume"
	"github.com/ugorji/go/codec"
	apiv1 "k8s.io/api/core/v1"
	k8sErrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

type volumeOptions struct {
	Plugin       string
	StorageClass string `json:"storage-class"`
	Capacity     resource.Quantity
	AccessModes  string `json:"access-modes"`
	Reference    string `json:"reference"`
	PullPolicy   string `json:"pull-policy"`
}

const (
	pluginEmptyDir  = "emptyDir"
	pluginEphemeral = "ephemeral"
	// pluginImage mounts an OCI image (or artifact) as a read-only volume,
	// requires kubernetes >= 1.36 (ImageVolume feature GA).
	pluginImage = "image"
)

var allowedNonPersistentVolumes = set.FromValues(pluginEmptyDir, pluginEphemeral, pluginImage)

// Never is intentionally not allowed: it would require some component
// actively pre-pulling images on the cluster nodes.
var allowedImagePullPolicies = set.FromValues(
	string(apiv1.PullAlways),
	string(apiv1.PullIfNotPresent),
)

const defaultImageVolumePullPolicy = apiv1.PullIfNotPresent

func (opts *volumeOptions) isPersistent() bool {
	return !allowedNonPersistentVolumes.Includes(opts.Plugin)
}

func createVolumesForApp(ctx context.Context, client *ClusterClient, app *appTypes.App) ([]apiv1.Volume, []apiv1.VolumeMount, error) {
	volumes, err := servicemanager.Volume.ListByApp(ctx, app.Name)
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	var kubeVolumes []apiv1.Volume
	var kubeMounts []apiv1.VolumeMount
	for i := range volumes {
		opts, err := validateVolume(&volumes[i])
		if err != nil {
			return nil, nil, err
		}
		err = checkVolumePluginEnabled(client, app.Pool, &volumes[i], opts)
		if err != nil {
			return nil, nil, err
		}
		if opts.isPersistent() {
			err = createVolume(ctx, client, &volumes[i], opts)
			if err != nil {
				return nil, nil, err
			}
		}
		volume, mounts, err := bindsForVolume(ctx, &volumes[i], opts, app.Name)
		if err != nil {
			return nil, nil, err
		}
		kubeMounts = append(kubeMounts, mounts...)
		kubeVolumes = append(kubeVolumes, *volume)
	}
	return kubeVolumes, kubeMounts, nil
}

func bindsForVolume(ctx context.Context, v *volumeTypes.Volume, opts *volumeOptions, appName string) (*apiv1.Volume, []apiv1.VolumeMount, error) {
	var kubeMounts []apiv1.VolumeMount
	binds, err := servicemanager.Volume.BindsForApp(ctx, v, appName)
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	allReadOnly := true
	for _, b := range binds {
		readOnly := b.ReadOnly
		if opts.Plugin == pluginImage {
			// image volumes are always mounted read-only by the kubelet
			readOnly = true
		}
		kubeMounts = append(kubeMounts, apiv1.VolumeMount{
			Name:      volumeName(v.Name),
			MountPath: b.ID.MountPoint,
			ReadOnly:  readOnly,
		})
		if !readOnly {
			allReadOnly = false
		}
	}
	kubeVol := apiv1.Volume{
		Name: volumeName(v.Name),
	}
	if opts.isPersistent() {
		kubeVol.VolumeSource = apiv1.VolumeSource{
			PersistentVolumeClaim: &apiv1.PersistentVolumeClaimVolumeSource{
				ClaimName: volumeClaimName(v.Name),
				ReadOnly:  allReadOnly,
			},
		}
	} else {
		kubeVol.VolumeSource, err = nonPersistentVolume(v, opts)
		if err != nil {
			return nil, nil, err
		}
	}
	return &kubeVol, kubeMounts, nil
}

func nonPersistentVolume(v *volumeTypes.Volume, opts *volumeOptions) (apiv1.VolumeSource, error) {
	var volumeSrc apiv1.VolumeSource
	if opts.Plugin == pluginImage {
		volumeSrc = apiv1.VolumeSource{
			Image: &apiv1.ImageVolumeSource{
				Reference:  opts.Reference,
				PullPolicy: apiv1.PullPolicy(opts.PullPolicy),
			},
		}
	} else if opts.Plugin == pluginEphemeral {
		labelSet := provision.VolumeLabels(provision.VolumeLabelsOpts{
			Name:   v.Name,
			Prefix: tsuruLabelPrefix,
			Pool:   v.Pool,
			Plan:   v.Plan.Name,
			Team:   v.TeamOwner,
		})
		var accessModes []apiv1.PersistentVolumeAccessMode
		for am := range strings.SplitSeq(opts.AccessModes, ",") {
			accessModes = append(accessModes, apiv1.PersistentVolumeAccessMode(am))
		}
		volumeSrc = apiv1.VolumeSource{
			Ephemeral: &apiv1.EphemeralVolumeSource{
				VolumeClaimTemplate: &apiv1.PersistentVolumeClaimTemplate{
					ObjectMeta: metav1.ObjectMeta{
						Labels: labelSet.ToLabels(),
					},

					Spec: apiv1.PersistentVolumeClaimSpec{
						StorageClassName: &opts.StorageClass,
						AccessModes:      accessModes,
						Resources: apiv1.VolumeResourceRequirements{
							Requests: apiv1.ResourceList{
								apiv1.ResourceStorage: opts.Capacity,
							},
						},
					},
				},
			},
		}
	} else {
		data, err := json.Marshal(map[string]any{
			opts.Plugin: v.Opts,
		})
		if err != nil {
			return volumeSrc, errors.WithStack(err)
		}
		h := &codec.JsonHandle{}
		dec := codec.NewDecoderBytes(data, h)
		err = dec.Decode(&volumeSrc)
		if err != nil {
			return volumeSrc, errors.WithStack(err)
		}
	}
	return volumeSrc, nil
}

func validateVolume(v *volumeTypes.Volume) (*volumeOptions, error) {
	var opts volumeOptions
	err := v.UnmarshalPlan(&opts)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if opts.Plugin != "" && opts.StorageClass != "" && opts.isPersistent() {
		return nil, errors.New("both volume plan plugin and storage-class cannot be set")
	}
	if opts.Plugin == "" && opts.StorageClass == "" {
		return nil, errors.New("both volume plan plugin and storage-class are empty")
	}
	if opts.Plugin == pluginEmptyDir {
		return &opts, nil
	}
	if opts.Plugin == pluginImage {
		return validateImageVolume(v, &opts)
	}
	if capRaw, ok := v.Opts["capacity"]; ok {
		opts.Capacity, err = resource.ParseQuantity(capRaw)
		if err != nil {
			return nil, errors.Wrap(err, "unable to parse `capacity` opt")
		}
	}
	if opts.Capacity.IsZero() {
		return nil, errors.New("capacity is mandatory either in plan or as volume opts")
	}
	if accessModesRaw, ok := v.Opts["access-modes"]; ok {
		opts.AccessModes = accessModesRaw
	}
	if opts.AccessModes == "" {
		return nil, errors.New("access-modes is mandatory either in plan or as volume opts")
	}
	return &opts, nil
}

func checkVolumePluginEnabled(client *ClusterClient, pool string, v *volumeTypes.Volume, opts *volumeOptions) error {
	if opts.Plugin == pluginImage && !client.imageVolumesEnabled(pool) {
		return errors.Errorf("volume %q uses the %q plugin, which is not enabled on cluster %q for pool %q (cluster custom data %q)", v.Name, pluginImage, client.Name, pool, enableImageVolumesKey)
	}
	return nil
}

func validateImageVolume(v *volumeTypes.Volume, opts *volumeOptions) (*volumeOptions, error) {
	if ref, ok := v.Opts["reference"]; ok {
		opts.Reference = ref
	}
	if pullPolicy, ok := v.Opts["pull-policy"]; ok {
		opts.PullPolicy = pullPolicy
	}
	if pullPolicy, ok := v.Opts["pullPolicy"]; ok {
		opts.PullPolicy = pullPolicy
	}
	opts.Reference = strings.TrimSpace(opts.Reference)
	if opts.Reference == "" {
		return nil, errors.New("reference is mandatory for image volumes either in plan or as volume opts")
	}
	if opts.PullPolicy == "" {
		opts.PullPolicy = string(defaultImageVolumePullPolicy)
	}
	if !allowedImagePullPolicies.Includes(opts.PullPolicy) {
		return nil, errors.Errorf("invalid pull-policy %q for image volume, valid values are: Always, IfNotPresent", opts.PullPolicy)
	}
	return opts, nil
}

func pvcForVolume(ctx context.Context, client *ClusterClient, name string) ([]apiv1.PersistentVolumeClaim, error) {
	labelSet := provision.VolumeLabels(provision.VolumeLabelsOpts{
		Name:   name,
		Prefix: tsuruLabelPrefix,
	})
	pvcItems, err := client.CoreV1().PersistentVolumeClaims("").List(ctx, metav1.ListOptions{
		LabelSelector: labels.SelectorFromSet(labels.Set(labelSet.ToVolumeSelector())).String(),
	})
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return pvcItems.Items, nil
}

func deleteVolume(ctx context.Context, client *ClusterClient, name string) error {
	err := client.CoreV1().PersistentVolumes().Delete(ctx, volumeName(name), metav1.DeleteOptions{
		PropagationPolicy: propagationPtr(metav1.DeletePropagationForeground),
	})
	if err != nil && !k8sErrors.IsNotFound(err) {
		return errors.WithStack(err)
	}
	pvcItems, err := pvcForVolume(ctx, client, name)
	if err != nil {
		return err
	}
	for _, pvc := range pvcItems {
		err = client.CoreV1().PersistentVolumeClaims(pvc.Namespace).Delete(ctx, pvc.Name, metav1.DeleteOptions{
			PropagationPolicy: propagationPtr(metav1.DeletePropagationForeground),
		})
		if err != nil && !k8sErrors.IsNotFound(err) {
			return err
		}
	}
	return nil
}

func createVolume(ctx context.Context, client *ClusterClient, v *volumeTypes.Volume, opts *volumeOptions) error {
	namespace, err := getNamespaceForVolume(ctx, client, v)
	if err != nil {
		return err
	}
	labelSet := provision.VolumeLabels(provision.VolumeLabelsOpts{
		Name:   v.Name,
		Prefix: tsuruLabelPrefix,
		Pool:   v.Pool,
		Plan:   v.Plan.Name,
		Team:   v.TeamOwner,
	})
	capacity := apiv1.ResourceList{
		apiv1.ResourceStorage: opts.Capacity,
	}
	var accessModes []apiv1.PersistentVolumeAccessMode
	for am := range strings.SplitSeq(opts.AccessModes, ",") {
		accessModes = append(accessModes, apiv1.PersistentVolumeAccessMode(am))
	}
	var volName string
	var selector *metav1.LabelSelector
	if opts.Plugin != "" {
		pvSpec := apiv1.PersistentVolumeSpec{}
		var data []byte
		data, err = json.Marshal(map[string]any{
			opts.Plugin: v.Opts,
		})
		if err != nil {
			return errors.WithStack(err)
		}
		h := &codec.JsonHandle{}
		dec := codec.NewDecoderBytes(data, h)
		err = dec.Decode(&pvSpec)
		if err != nil {
			return errors.Wrapf(err, "unable to decode as pv spec: %s", string(data))
		}
		pvSpec.Capacity = capacity
		pvSpec.AccessModes = accessModes
		pv := &apiv1.PersistentVolume{
			ObjectMeta: metav1.ObjectMeta{
				Name:   volumeName(v.Name),
				Labels: labelSet.ToLabels(),
			},
			Spec: pvSpec,
		}
		_, err = client.CoreV1().PersistentVolumes().Create(ctx, pv, metav1.CreateOptions{})
		if err != nil && !k8sErrors.IsAlreadyExists(err) {
			return errors.WithStack(err)
		}
		selector = &metav1.LabelSelector{
			MatchLabels: labelSet.ToVolumeSelector(),
		}
		volName = volumeName(v.Name)
	}
	pvc := &apiv1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:   volumeClaimName(v.Name),
			Labels: labelSet.ToLabels(),
		},
		Spec: apiv1.PersistentVolumeClaimSpec{
			Resources: apiv1.VolumeResourceRequirements{
				Requests: capacity,
			},
			AccessModes:      accessModes,
			Selector:         selector,
			VolumeName:       volName,
			StorageClassName: &opts.StorageClass,
		},
	}
	_, err = client.CoreV1().PersistentVolumeClaims(namespace).Create(ctx, pvc, metav1.CreateOptions{})
	if err != nil && !k8sErrors.IsAlreadyExists(err) {
		return errors.WithStack(err)
	}
	return nil
}

func volumeExists(ctx context.Context, client *ClusterClient, name string) (bool, error) {
	_, err := client.CoreV1().PersistentVolumes().Get(ctx, volumeName(name), metav1.GetOptions{})
	if err == nil || !k8sErrors.IsNotFound(err) {
		return true, err
	}
	pvcItems, err := pvcForVolume(ctx, client, name)
	if err != nil {
		return false, err
	}
	if len(pvcItems) > 0 {
		return true, nil
	}
	return false, nil
}

func getNamespaceForVolume(ctx context.Context, client *ClusterClient, v *volumeTypes.Volume) (string, error) {
	binds, err := servicemanager.Volume.Binds(ctx, v)
	if err != nil {
		return "", err
	}
	if len(binds) == 0 {
		return client.PoolNamespace(v.Pool), nil
	}
	var namespace string
	for _, b := range binds {
		ns, err := client.appNamespaceByName(ctx, b.ID.App)
		if err != nil {
			return "", err
		}
		if namespace == "" {
			namespace = ns
			continue
		}
		if ns != namespace {
			return "", errors.Errorf("multiple namespaces for volume not allowed: %q and %q", ns, namespace)
		}
	}
	return namespace, nil
}
