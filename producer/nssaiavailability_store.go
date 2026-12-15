// Copyright 2019 free5GC.org
//
// SPDX-License-Identifier: Apache-2.0
//

/*
 * NSSF NSSAI Availability
 *
 * NSSF NSSAI Availability Service
 */

package producer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"github.com/omec-project/nssf/factory"
	"github.com/omec-project/nssf/logger"
	"github.com/omec-project/nssf/util"
	"github.com/omec-project/openapi/v2/models"
	"github.com/omec-project/openapi/v2/utils"
)

// NSSAIAvailability DELETE method
func NSSAIAvailabilityDeleteProcedure(nfId string) *models.ProblemDetails {
	factory.ConfigLock.Lock()
	defer factory.ConfigLock.Unlock()
	for i, amfConfig := range factory.NssfConfig.Configuration.AmfList {
		if amfConfig.NfId == nfId {
			factory.NssfConfig.Configuration.AmfList = append(
				factory.NssfConfig.Configuration.AmfList[:i],
				factory.NssfConfig.Configuration.AmfList[i+1:]...)
			return nil
		}
	}

	problemDetails := utils.ProblemDetails(
		util.UNSUPPORTED_RESOURCE,
		http.StatusNotFound,
		fmt.Sprintf("AMF ID '%s' does not exist", nfId),
	)
	return problemDetails
}

// NSSAIAvailability PATCH method
func NSSAIAvailabilityPatchProcedure(nssaiAvailabilityUpdateInfo []models.PatchItem, nfId string) (
	*models.AuthorizedNssaiAvailabilityInfo, *models.ProblemDetails,
) {
	response := models.NewAuthorizedNssaiAvailabilityInfoWithDefaults()

	// Provide JSON string with null or empty value in `Value` of `PatchItem`
	for i, patchItem := range nssaiAvailabilityUpdateInfo {
		if reflect.ValueOf(patchItem.GetValue()).Kind() == reflect.Map {
			valueMap, ok := patchItem.GetValue().(map[string]any)
			if !ok {
				continue
			}
			_, exist := valueMap["sst"]
			_, notExist := valueMap["sd"]
			if exist && !notExist {
				nssaiAvailabilityUpdateInfo[i].GetValue().(map[string]any)["sd"] = ""
			}
		}
	}
	patchJSON, err := json.Marshal(nssaiAvailabilityUpdateInfo)
	if err != nil {
		logger.Nssaiavailability.Errorf("marshal error in NSSAIAvailabilityPatchProcedure: %+v", err)
		return nil, utils.ProblemDetailsSystemFailure(err.Error())
	}

	patch, err := jsonpatch.DecodePatch(patchJSON)
	if err != nil {
		problemDetails := utils.ProblemDetailsMalformedRequestSyntax(err.Error())
		return nil, problemDetails
	}

	// Lookup, patch and write-back happen under a single write lock so that the AMF
	// index cannot become stale and a failed patch leaves the configuration untouched.
	problemDetails := func() *models.ProblemDetails {
		factory.ConfigLock.Lock()
		defer factory.ConfigLock.Unlock()

		amfIdx := -1
		for i := range factory.NssfConfig.Configuration.AmfList {
			if factory.NssfConfig.Configuration.AmfList[i].NfId == nfId {
				amfIdx = i
				break
			}
		}
		if amfIdx < 0 {
			return utils.ProblemDetails(
				util.UNSUPPORTED_RESOURCE,
				http.StatusNotFound,
				fmt.Sprintf("AMF ID '%s' does not exist", nfId),
			)
		}

		// Since json-patch package does not have idea of optional field of datatype,
		// provide with null or empty value instead of omitting the field
		var (
			temp                           []models.SupportedNssaiAvailabilityData
			configData, original, modified []byte
		)
		configData, err = json.Marshal(factory.NssfConfig.Configuration.AmfList[amfIdx].SupportedNssaiAvailabilityData)
		if err != nil {
			logger.Nssaiavailability.Errorf("marshal error in NSSAIAvailabilityPatchProcedure: %+v", err)
			return utils.ProblemDetailsSystemFailure(err.Error())
		}
		if err = json.Unmarshal(configData, &temp); err != nil {
			logger.Nssaiavailability.Errorf("unmarshal error in NSSAIAvailabilityPatchProcedure: %+v", err)
			return utils.ProblemDetailsSystemFailure(err.Error())
		}
		const dummyString string = "DUMMY"
		for i := range temp {
			for j := range temp[i].GetSupportedSnssaiList() {
				if temp[i].GetSupportedSnssaiList()[j].GetSd() == "" {
					temp[i].GetSupportedSnssaiList()[j].SetSd(dummyString)
				}
			}
		}
		original, err = json.Marshal(temp)
		if err != nil {
			logger.Nssaiavailability.Errorf("marshal error in NSSAIAvailabilityPatchProcedure: %+v", err)
			return utils.ProblemDetailsSystemFailure(err.Error())
		}
		original = bytes.ReplaceAll(original, []byte(dummyString), []byte(""))

		// TODO: Check if returned HTTP status codes or problem details are proper when errors occur
		modified, err = patch.Apply(original)
		if err != nil {
			return utils.ProblemDetails(util.INVALID_REQUEST, http.StatusConflict, err.Error())
		}

		// Decode into a fresh value and commit only on success
		var updated []models.SupportedNssaiAvailabilityData
		if err = json.Unmarshal(modified, &updated); err != nil {
			return utils.ProblemDetails(util.INVALID_REQUEST, http.StatusBadRequest, err.Error())
		}
		factory.NssfConfig.Configuration.AmfList[amfIdx].SupportedNssaiAvailabilityData = updated
		return nil
	}()
	if problemDetails != nil {
		return nil, problemDetails
	}

	// Return all authorized NSSAI availability information
	authorizedNssaiAvailabilityDataList, err := util.AuthorizeOfAmfFromConfig(nfId)
	response.SetAuthorizedNssaiAvailabilityData(authorizedNssaiAvailabilityDataList)
	if err != nil {
		logger.Nssaiavailability.Errorf("util AuthorizeOfAmfFromConfig error in NSSAIAvailabilityPatchProcedure: %+v", err)
	}

	// TODO: Return authorized NSSAI availability information of updated TAI only

	return response, nil
}

// NSSAIAvailability PUT method
func NSSAIAvailabilityPutProcedure(nssaiAvailabilityInfo models.NssaiAvailabilityInfo, nfId string) (
	*models.AuthorizedNssaiAvailabilityInfo, *models.ProblemDetails,
) {
	response := models.NewAuthorizedNssaiAvailabilityInfoWithDefaults()

	for _, s := range nssaiAvailabilityInfo.GetSupportedNssaiAvailabilityData() {
		tai := s.GetTai()
		if !util.CheckSupportedNssaiInPlmn(s.GetSupportedSnssaiList(), tai.GetPlmnId()) {
			problemDetails := utils.ProblemDetails(
				util.UNSUPPORTED_RESOURCE,
				http.StatusForbidden,
				"S-NSSAI in Requested NSSAI is not supported in PLMN",
			)
			problemDetails.SetCause(utils.CauseSnssaiNotSupported)
			return nil, problemDetails
		}
	}

	// TODO: Currently authorize all the provided S-NSSAIs
	//       Take some issue into consideration e.g. operator policies

	hitAmf := false
	// Find AMF configuration of given NfId
	// If found, then update the SupportedNssaiAvailabilityData
	factory.ConfigLock.Lock()
	for i, amfConfig := range factory.NssfConfig.Configuration.AmfList {
		if amfConfig.NfId == nfId {
			factory.NssfConfig.Configuration.AmfList[i].SupportedNssaiAvailabilityData = nssaiAvailabilityInfo.GetSupportedNssaiAvailabilityData()

			hitAmf = true
			break
		}
	}
	factory.ConfigLock.Unlock()

	// If no AMF record is found, create a new one
	if !hitAmf {
		var amfConfig factory.AmfConfig
		amfConfig.NfId = nfId
		amfConfig.SupportedNssaiAvailabilityData = nssaiAvailabilityInfo.GetSupportedNssaiAvailabilityData()
		factory.ConfigLock.Lock()
		factory.NssfConfig.Configuration.AmfList = append(factory.NssfConfig.Configuration.AmfList, amfConfig)
		factory.ConfigLock.Unlock()
	}

	// Return all authorized NSSAI availability information
	// a.AuthorizedNssaiAvailabilityData, _ = authorizeOfAmfFromConfig(nfId)

	// Return authorized NSSAI availability information of updated TAI only
	for _, s := range nssaiAvailabilityInfo.GetSupportedNssaiAvailabilityData() {
		authorizedNssaiAvailabilityData, err := util.AuthorizeOfAmfTaFromConfig(nfId, s.GetTai())
		if err == nil {
			response.SetAuthorizedNssaiAvailabilityData(append(response.GetAuthorizedNssaiAvailabilityData(), authorizedNssaiAvailabilityData))
		} else {
			logger.Nssaiavailability.Warnln(err.Error())
		}
	}

	return response, nil
}
